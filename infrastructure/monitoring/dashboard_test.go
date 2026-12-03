//go:build integration

package monitoring_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type dashboard struct {
	UID    string `json:"uid"`
	Panels []struct {
		ID      int               `json:"id"`
		Targets []dashboardTarget `json:"targets"`
	} `json:"panels"`
}

type dashboardTarget struct {
	RefID      string `json:"refId"`
	Expr       string `json:"expr"`
	Datasource struct {
		UID string `json:"uid"`
	} `json:"datasource"`
}

func (d dashboard) target(t *testing.T, panelID int, refID string) dashboardTarget {
	t.Helper()
	for _, panel := range d.Panels {
		if panel.ID == panelID {
			for _, target := range panel.Targets {
				if target.RefID == refID && target.Expr != "" {
					return target
				}
			}
		}
	}
	t.Fatalf("dashboard has no query %s in panel %d", refID, panelID)
	return dashboardTarget{}
}

func loadDashboard(t *testing.T) dashboard {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(repositoryRoot(t), "infrastructure/monitoring/grafana/dashboards/product-service.json"))
	if err != nil {
		t.Fatal(err)
	}
	var result dashboard
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	// go test runs this package from infrastructure/monitoring.
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}
