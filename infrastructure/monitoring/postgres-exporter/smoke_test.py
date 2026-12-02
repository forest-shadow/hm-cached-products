#!/usr/bin/env python3
"""Exercise the real monitoring configuration in an isolated Compose project.

Run from any directory: python3 infrastructure/monitoring/postgres-exporter/smoke_test.py
Requires Docker Compose and access to the pinned images. No Python dependencies.
"""

import copy
import json
import pathlib
import re
import subprocess
import tempfile
import time
import urllib.parse
import uuid


ROOT = pathlib.Path(__file__).resolve().parents[3]


def run(args, **kwargs):
    return subprocess.run(args, cwd=ROOT, text=True, check=True,
                          stdout=subprocess.PIPE, stderr=subprocess.PIPE, **kwargs).stdout


def eventually(check, timeout=60):
    deadline = time.monotonic() + timeout
    last_error = None
    while time.monotonic() < deadline:
        try:
            value = check()
            if value:
                return value
        except (AssertionError, subprocess.CalledProcessError, ValueError, KeyError) as error:
            last_error = error
        time.sleep(0.5)
    raise AssertionError(f"Condition did not become true: {last_error}")


def main():
    source = json.loads(run(["docker", "compose", "config", "--format", "json"]))
    names = ("postgres", "postgres-monitoring-init", "postgres-metrics", "prometheus", "grafana")
    services = {name: copy.deepcopy(source["services"][name]) for name in names}
    for service in services.values():
        service.pop("ports", None)
        # Anonymous volumes belong only to this test; bind mounts use the actual repo files.
        for volume in service.get("volumes", []):
            if volume["type"] == "volume":
                volume.pop("source", None)
    services["prometheus"].pop("depends_on", None)
    # Do not let shell overrides point the smoke test at an external database.
    services["postgres-monitoring-init"]["environment"].update(
        POSTGRES_MONITOR_PASSWORD="monitoring_smoke")
    services["postgres-metrics"]["environment"].update(
        DATA_SOURCE_USER="products_monitor", DATA_SOURCE_PASS="monitoring_smoke")
    config = {"services": services, "networks": {"default": {}}}
    temp_dir = ROOT / "tmp"
    temp_dir.mkdir(exist_ok=True)
    with tempfile.NamedTemporaryFile(mode="w", suffix=".json", dir=temp_dir,
                                     delete=False) as handle:
        json.dump(config, handle)
        config_path = pathlib.Path(handle.name)
    project = "hm-metrics-smoke-" + uuid.uuid4().hex[:8]
    compose = ["docker", "compose", "-p", project, "-f", str(config_path.relative_to(ROOT))]
    sessions = []

    def dc(*args, **kwargs):
        return run(compose + list(args), **kwargs)

    def sql(statement):
        return dc("exec", "-T", "postgres", "psql", "-U", "postgres", "-d", "products",
                  "-v", "ON_ERROR_STOP=1", "-Atc", statement)

    def get(url):
        return dc("exec", "-T", "postgres-metrics", "wget", "-qO-", url)

    def metrics():
        return get("http://localhost:9187/metrics")

    def samples(name, **labels):
        values = []
        for line in metrics().splitlines():
            match = re.fullmatch(r"([^ {]+)(?:\{(.*)\})?\s+(\S+)", line)
            if match and match[1] == name:
                actual = dict(re.findall(r'(\w+)="([^"]*)"', match[2] or ""))
                if all(actual.get(key) == value for key, value in labels.items()):
                    values.append(float(match[3]))
        return values

    def sample(name, **labels):
        values = samples(name, **labels)
        assert values, f"Missing metric: {name} {labels}"
        return max(values)

    def waiting(database="products"):
        assert sample("pg_scrape_collector_success", collector="stat_activity") == 1
        assert samples("pg_stat_activity_count", datname=database), "Missing database activity"
        return sum(samples("pg_stat_activity_count", datname=database, wait_event_type="Lock"))

    def query(expression):
        url = "http://prometheus:9090/api/v1/query?" + urllib.parse.urlencode({"query": expression})
        response = json.loads(get(url))
        assert response["status"] == "success", response
        return response["data"]["result"]

    def session():
        proc = subprocess.Popen(
            compose + ["exec", "-T", "postgres", "psql", "-U", "postgres", "-d", "products",
                       "-v", "ON_ERROR_STOP=1", "-Atq"],
            cwd=ROOT, text=True, stdin=subprocess.PIPE, stdout=subprocess.DEVNULL,
            stderr=subprocess.PIPE)
        sessions.append(proc)
        return proc

    def send(proc, statement):
        proc.stdin.write(statement + "\n")
        proc.stdin.flush()

    try:
        dc("up", "-d", "--wait", "--wait-timeout", "120", *names)
        dc("exec", "-T", "prometheus", "/bin/promtool", "check", "config", "/etc/prometheus/prometheus.yml")
        assert waiting() == 0
        assert sample("pg_up") == 1
        assert sql("SELECT pg_has_role('products_monitor', 'pg_read_all_stats', 'MEMBER')").strip() == "t"
        assert sample("pg_locks_count", datname="products", mode="rowsharelock") == 0
        statuses = samples("pg_scrape_collector_success")
        assert len(statuses) == 3 and all(value == 1 for value in statuses), statuses
        print("OK: three native collectors, Prometheus config, role grants and idle metrics", flush=True)

        sql("CREATE TABLE monitoring_smoke (id int PRIMARY KEY, value int); "
            "INSERT INTO monitoring_smoke VALUES (1, 0), (2, 0)")
        blocker, waiter = session(), session()
        send(blocker, "BEGIN; SELECT id FROM monitoring_smoke WHERE id = 1 FOR UPDATE;")
        eventually(lambda: int(sql("SELECT count(*) FROM pg_stat_activity WHERE datname='products' "
                                   "AND state='idle in transaction'")) == 1)
        send(waiter, "BEGIN; UPDATE monitoring_smoke SET value = value + 1 WHERE id = 1;")
        eventually(lambda: waiting() == 1)
        eventually(lambda: sum(samples("pg_stat_activity_count", datname="products", state="idle in transaction")) >= 1)
        eventually(lambda: sample("pg_stat_activity_max_tx_duration", datname="products", state="idle in transaction") >= 1)
        eventually(lambda: query('sum(pg_stat_activity_count{job="postgres",datname="products",wait_event_type="Lock"}) == 1'))
        assert waiting("postgres") == 0
        assert sample("pg_locks_count", datname="products", mode="rowsharelock") >= 1
        print("OK: row-lock wait, lock modes, idle transaction, database isolation and Prometheus scrape", flush=True)
        send(blocker, "COMMIT;")
        eventually(lambda: waiting() == 0)
        # Wait until UPDATE completes before committing the waiting transaction.
        eventually(lambda: int(sql("SELECT count(*) FROM pg_stat_activity WHERE datname='products' "
                                   "AND state='idle in transaction'")) == 1)
        send(waiter, "COMMIT;")
        eventually(lambda: sum(samples("pg_stat_activity_count", datname="products", state="idle in transaction")) == 0)
        print("OK: releasing the lock returns wait and transaction gauges to zero", flush=True)

        # Reuse the two sessions to create an actual deadlock in the disposable table.
        before = sample("pg_stat_database_deadlocks", datname="products")
        send(blocker, "BEGIN; UPDATE monitoring_smoke SET value = value + 1 WHERE id = 1;")
        send(waiter, "BEGIN; UPDATE monitoring_smoke SET value = value + 1 WHERE id = 2;")
        eventually(lambda: int(sql("SELECT count(*) FROM pg_stat_activity WHERE datname='products' "
                                   "AND state='idle in transaction'")) == 2)
        send(blocker, "UPDATE monitoring_smoke SET value = value + 1 WHERE id = 2;")
        eventually(lambda: waiting() == 1)
        send(waiter, "UPDATE monitoring_smoke SET value = value + 1 WHERE id = 1;")
        eventually(lambda: sample("pg_stat_database_deadlocks", datname="products") > before)
        # ON_ERROR_STOP exits the deadlock victim, rolling its transaction back.
        for proc in (blocker, waiter):
            if proc.poll() is None:
                try:
                    send(proc, "ROLLBACK;")
                except BrokenPipeError:
                    pass
        print("OK: actual deadlock increments the PostgreSQL counter", flush=True)

        eventually(lambda: json.loads(get("http://grafana:3000/api/health"))["database"] == "ok")
        dashboard = json.loads(get("http://grafana:3000/api/dashboards/uid/product-service"))["dashboard"]
        for panel in dashboard["panels"]:
            for target in panel.get("targets", []):
                expression = target["expr"].replace("$database", "products").replace("$__rate_interval", "1m")
                query(expression)  # Prometheus must accept every provisioned panel expression.
        print("OK: Grafana provisioning and every dashboard PromQL expression", flush=True)

        # Fail one native collector, while the other collectors and HTTP endpoint keep working.
        dc("exec", "-T", "postgres", "psql", "-U", "postgres", "-d", "postgres", "-v", "ON_ERROR_STOP=1",
           "-c", "REVOKE SELECT ON pg_stat_activity FROM PUBLIC")
        eventually(lambda: query('pg_scrape_collector_success{job="postgres",collector="stat_activity"} == 0'))
        assert query('up{job="postgres"} == 1'), 'HTTP can succeed while a collector fails'
        assert query('pg_scrape_collector_success{job="postgres",collector="locks"} == 1')
        wait_panel = next(panel for panel in dashboard["panels"] if panel.get("title") == "Ожидающие блокировку сессии")
        wait_expression = wait_panel["targets"][0]["expr"].replace("$database", "products")
        assert not query(wait_expression), 'Failed collection must not appear as zero waiting sessions'
        dc("exec", "-T", "postgres", "psql", "-U", "postgres", "-d", "postgres", "-v", "ON_ERROR_STOP=1",
           "-c", "GRANT SELECT ON pg_stat_activity TO PUBLIC")
        eventually(lambda: query('pg_scrape_collector_success{job="postgres",collector="stat_activity"} == 1'))
        dc("stop", "postgres")
        eventually(lambda: query('pg_up{job="postgres"} == 0'))
        assert not query(wait_expression), 'Database outage must not appear as zero waiting sessions'
        print("OK: partial collector failure and database outage remain visible", flush=True)
    except Exception:
        print(dc("logs", "--tail=50", "postgres-metrics", "prometheus", "grafana"))
        raise
    finally:
        for proc in sessions:
            if proc.poll() is None:
                proc.terminate()
            proc.wait(timeout=10)
        try:
            dc("down", "--volumes", "--remove-orphans", "--timeout", "5")
        finally:
            config_path.unlink(missing_ok=True)


if __name__ == "__main__":
    main()
