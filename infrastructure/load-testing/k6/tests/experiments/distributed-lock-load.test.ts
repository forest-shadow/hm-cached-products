// Exercise experiment orchestration in isolation; never touch Docker or a DB.
import assert from 'node:assert/strict';
import { execFile } from 'node:child_process';
import { chmod, copyFile, mkdir, mkdtemp, readFile, readdir, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { promisify } from 'node:util';

const execute = promisify(execFile);
interface Event {
  tool: string;
  args: string[];
  mode: string;
  singleflight: string;
  namespace: string;
  targets: string;
  rate: string;
  vus: string;
  dsn: string;
}

async function experiment(repeats: number, failOn = '') {
  const root = await mkdtemp(join(tmpdir(), 'distributed-lock-load-'));
  const directory = join(root, 'infrastructure/load-testing/k6');
  await mkdir(join(directory, 'experiments'), { recursive: true });
  await mkdir(join(directory, 'shared')); await mkdir(join(directory, 'read'));
  await mkdir(join(root, 'bin'));
  await copyFile(new URL('../../experiments/distributed-lock-load.sh', import.meta.url), join(directory, 'experiments/distributed-lock-load.sh'));
  for (const name of ['wait-http.sh', 'open-grafana.sh']) {
    await copyFile(new URL(`../../shared/${name}`, import.meta.url), join(directory, 'shared', name));
  }
  await copyFile(new URL('../../read/run.sh', import.meta.url), join(directory, 'read/run.sh'));
  await copyFile(new URL('../../shared/run-phases.sh', import.meta.url), join(directory, 'shared/run-phases.sh'));
  const trace = join(root, 'trace.jsonl');
  const recorder = `
import { appendFileSync, writeFileSync, existsSync, readFileSync } from 'node:fs';
import { dirname } from 'node:path';
const e=process.env, args=process.argv.slice(2);
function record(tool) { appendFileSync(e.TRACE, JSON.stringify({tool,args,mode:e.APP_REDIS_DISTRIBUTED_LOCK_ENABLED,
  singleflight:e.APP_REDIS_SINGLEFLIGHT_ENABLED,namespace:e.APP_REDIS_NAMESPACE,targets:e.BASE_URLS,
  rate:e.RATE,vus:e.PRE_ALLOCATED_VUS,dsn:e.APP_POSTGRES_DSN})+'\\n'); }
`;
  const commands: Record<string, string> = {
    docker: recorder + `record('docker'); if(args.includes('pg_dump')) console.log('-- fixed benchmark dataset');
      if(args.includes('images')) console.log('[]');
      if(args.includes('config') && args.includes('--format')) console.log(JSON.stringify({services:{api:{environment:{
        APP_POSTGRES_PRODUCT_UPDATE_STRATEGY:'versioned_update', APP_REDIS_ADDR:e.APP_REDIS_ADDR,
        APP_REDIS_NAMESPACE:e.APP_REDIS_NAMESPACE, APP_REDIS_TTL:e.APP_REDIS_TTL, APP_REDIS_TIMEOUT:'321ms',
        APP_REDIS_SINGLEFLIGHT_ENABLED:e.APP_REDIS_SINGLEFLIGHT_ENABLED,
        APP_REDIS_DISTRIBUTED_LOCK_ENABLED:e.APP_REDIS_DISTRIBUTED_LOCK_ENABLED
      }}}}));
      if(args.includes('/scripts/read/scenario.ts')) {
        const setting=name=>args.find(a=>a.startsWith(name+'=')).slice(name.length+1);
        const path=e.MOCK_ROOT+'/artifacts/'+setting('SUMMARY_PATH').slice('/results/'.length);
        const phase=setting('PHASE');
        writeFileSync(path,JSON.stringify({phase,valid:!(e.FAIL_ON===e.APP_REDIS_DISTRIBUTED_LOCK_ENABLED && phase==='preparation')}));
      }`,
    git: `const args=process.argv.slice(2); console.log(args.includes('status')?' M source':args.includes('--short')?'abcdef0':'abcdef0123456789');`,
    // Give each repeat a distinct timestamp without adding real sleeps.
    date: recorder + `const path=e.TRACE+'.clock'; const n=existsSync(path)?Number(readFileSync(path,'utf8'))+1:0;
      writeFileSync(path,String(n)); console.log('20261215T1200'+String(n).padStart(2,'0')+'Z');`,
    curl: `console.log(JSON.stringify({data:{activeTargets:['api:8080','api-2:8080','api-3:8080'].map(instance=>({labels:{job:'api',instance},health:'up'}))}}));`,
  };
  for (const [name, body] of Object.entries(commands)) {
    const path = join(root, 'bin', name);
    await writeFile(path, '#!/usr/bin/env node\n' + body);
    await chmod(path, 0o755);
  }
  await writeFile(join(directory, 'shared/export-prometheus.sh'), `#!/usr/bin/env bash
set -euo pipefail
node --input-type=module - "$@" <<'JS'
${recorder}
record('export'); writeFileSync(dirname(args[0])+'/prometheus.json','{}');
JS
`);
  let code = 0;
  try {
    await execute('bash', [join(directory, 'experiments/distributed-lock-load.sh')], {
      cwd: root, timeout: 30000,
      env: { ...process.env, PATH: join(root, 'bin') + ':' + process.env.PATH, TRACE: trace, MOCK_ROOT: root,
        REPEATS: String(repeats), OPEN_GRAFANA: 'false', FAIL_ON: failOn,
        PRE_ALLOCATED_VUS_20: '20', PRE_ALLOCATED_VUS_200: '40', PREPARATION_DURATION: '10s',
        APP_REDIS_SINGLEFLIGHT_ENABLED: 'false', APP_REDIS_DISTRIBUTED_LOCK_ENABLED: 'invalid',
        BASE_URLS: 'http://wrong-api:8080', APP_POSTGRES_DSN: 'must-not-use-parent-database' },
    });
  } catch (error) { code = Number((error as { code: number }).code); }
  const events = (await readFile(trace, 'utf8')).trim().split('\n').map((line) => JSON.parse(line) as Event);
  return { root, events, code };
}

test('distributed experiment compares the same three APIs, data and image, alternating modes per repeat', async (t) => {
  const { root, events, code } = await experiment(2);
  t.after(() => rm(root, { recursive: true, force: true }));
  assert.equal(code, 0);
  const phases = events.filter((e) => e.args.includes('/scripts/read/scenario.ts'));
  const reads = phases.filter((e) => e.args.includes('PHASE=measurement'));
  assert.equal(phases.length, 16, 'each level uses the existing preparation and measurement runner');
  assert.equal(reads.length, 8);
  assert.deepEqual(reads.map((e) => e.mode), ['false', 'false', 'true', 'true', 'true', 'true', 'false', 'false']);
  assert.deepEqual(reads.map((e) => [e.rate, e.vus]), Array.from({ length: 4 }, () => [['20', '20'], ['200', '40']]).flat());
  assert.ok(reads.every((e) => e.singleflight === 'true' && e.targets === 'http://api:8080,http://api-2:8080,http://api-3:8080'));
  assert.ok(phases.every((e) => e.args.includes('-e') && e.args.includes('BASE_URLS=http://api:8080,http://api-2:8080,http://api-3:8080')));
  assert.ok(reads.every((e) => e.dsn.includes('/products_benchmark?')));
  assert.equal(new Set(reads.map((e) => e.namespace)).size, 4);
  const docker = events.filter((e) => e.tool === 'docker');
  assert.equal(docker.filter((e) => e.args.includes('build') && e.args.includes('api')).length, 1);
  assert.equal(docker.filter((e) => e.args.includes('down-to')).length, 1);
  assert.equal(docker.filter((e) => e.args.includes('pg_dump')).length, 1);
  assert.equal(events.filter((e) => e.tool === 'export').length, 8);
  assert.ok(docker.some((e) => e.args.includes('rm') && e.args.includes('api-2') && e.args.includes('api-3')));
  assert.ok(docker.at(-1)?.args.includes('compose.yaml'), 'restore the default Prometheus configuration');
  const sessions = await readdir(join(root, 'artifacts/distributed-lock/load'));
  assert.equal(sessions.length, 2);
  for (const session of sessions) {
    assert.ok(!(await readdir(join(root, 'artifacts/distributed-lock/load', session))).includes('README.md'));
    assert.match(await readFile(join(root, 'artifacts/distributed-lock/load', session, 'dataset.sql'), 'utf8'), /fixed benchmark dataset/);
    for (const mode of ['off', 'on']) {
      assert.ok(!(await readdir(join(root, 'artifacts/distributed-lock/load', session, mode))).includes('README.md'));
      const context = JSON.parse(await readFile(join(root, 'artifacts/distributed-lock/load', session, mode, 'context.json'), 'utf8'));
      assert.deepEqual(context.mode_order, context.repeat === 1 ? ['off', 'on'] : ['on', 'off']);
      assert.equal(context.planned_settings.APP_REDIS_TIMEOUT, '321ms', 'record the resolved Compose value');
      assert.equal(context.planned_settings.APP_REDIS_DISTRIBUTED_LOCK_ENABLED, String(mode === 'on'));
      assert.equal(context.planned_settings.APP_REDIS_SINGLEFLIGHT_ENABLED, 'true');
      assert.equal(context.working_tree_dirty, true);
      assert.equal(context.api_instances, 3);
    }
  }
});

test('invalid preparation with k6 exit zero prevents measurement and cleans up extra APIs', async (t) => {
  const { root, events, code } = await experiment(1, 'true');
  t.after(() => rm(root, { recursive: true, force: true }));
  assert.notEqual(code, 0);
  const phases = events.filter((e) => e.args.includes('/scripts/read/scenario.ts'));
  const reads = phases.filter((e) => e.args.includes('PHASE=measurement'));
  assert.deepEqual(reads.map((e) => [e.mode, e.rate]), [['false', '20'], ['false', '200']]);
  assert.equal(phases.length, 5);
  assert.equal(phases.at(-1)?.mode, 'true');
  assert.equal(events.filter((e) => e.tool === 'export').length, 2);
  const summary = phases.at(-1)!.args.find((arg) => arg.startsWith('SUMMARY_PATH='))!;
  const path = join(root, 'artifacts', summary.slice('SUMMARY_PATH=/results/'.length));
  const failed = JSON.parse(await readFile(path, 'utf8')) as { valid: boolean };
  assert.equal(failed.valid, false);
  const docker = events.filter((e) => e.tool === 'docker');
  assert.ok(docker.some((e) => e.args.includes('rm') && e.args.includes('api-2') && e.args.includes('api-3')));
  assert.ok(docker.at(-1)?.args.includes('compose.yaml'));
});
