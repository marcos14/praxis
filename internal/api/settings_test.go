package api

import (
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The execution limits are read by anyone, saved only with settings.manage, validated, put
// in force at once and kept for the next start.
func TestExecutionLimitsAreSavedAndApplied(t *testing.T) {
	ts, s := apiFixture(t)
	if code, body := req(t, ts, "GET", "/settings", "viewer", "", nil); code != 200 || !strings.Contains(body, `"max_concurrent":4`) || !strings.Contains(body, `"reserve_percent":10`) {
		t.Fatal(code, body)
	}
	if code, _ := req(t, ts, "PUT", "/settings", "requester", `{"max_concurrent":6,"max_vms":5,"reserve_percent":10}`, nil); code != 403 {
		t.Fatal(code)
	}
	for _, bad := range []string{`{"max_concurrent":0,"max_vms":5,"reserve_percent":10}`, `{"max_concurrent":6,"max_vms":65,"reserve_percent":10}`, `{"max_concurrent":6,"max_vms":5,"reserve_percent":51}`} {
		if code, body := req(t, ts, "PUT", "/settings", "admin", bad, nil); code != 400 {
			t.Fatal(bad, code, body)
		}
	}
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":6,"max_vms":5,"reserve_percent":15}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "GET", "/settings", "viewer", "", nil); code != 200 || !strings.Contains(body, `"max_concurrent":6`) || !strings.Contains(body, `"max_vms":5`) || !strings.Contains(body, `"reserve_percent":15`) {
		t.Fatal(code, body)
	}
	if _, body := req(t, ts, "GET", "/resources", "viewer", "", nil); !strings.Contains(body, "Medição de recursos desativada") {
		t.Fatal(body)
	}
	var n int
	if err := s.DB.QueryRow("SELECT count(*) FROM events WHERE kind='settings_saved' AND message LIKE '%6 demanda(s) e 5 VM(s)%15%'").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	// The zone of the installation: the default while none was saved, refused when not an IANA
	// name, in force at once when saved.
	if _, body := req(t, ts, "GET", "/settings", "viewer", "", nil); !strings.Contains(body, `"timezone":"America/Sao_Paulo"`) {
		t.Fatal(body)
	}
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":6,"max_vms":5,"reserve_percent":15,"timezone":"Brasil/Recife"}`, nil); code != 400 || !strings.Contains(body, "fuso horário") {
		t.Fatal(code, body)
	}
	before := core.Zone()
	t.Cleanup(func() { core.SetZone(before) })
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":6,"max_vms":5,"reserve_percent":15,"timezone":" America/Manaus "}`, nil); code != 200 || !strings.Contains(body, `"timezone":"America/Manaus"`) {
		t.Fatal(code, body)
	}
	if core.Zone().String() != "America/Manaus" {
		t.Fatal(core.Zone())
	}
}

// The drain for a deployment is asked and cancelled only with settings.manage, with a wait from one
// minute to a day; anyone reads it in /system, with what still runs, and the panel keeps answering.
func TestDrainIsAskedByTheAdministratorAndShownToEveryone(t *testing.T) {
	ts, s := apiFixture(t)
	if code, body := req(t, ts, "GET", "/system", "viewer", "", nil); code != 200 || !strings.Contains(body, `"drain":{"active":false`) {
		t.Fatal(code, body)
	}
	if code, _ := req(t, ts, "POST", "/system/drain", "requester", `{"minutes":30}`, nil); code != 403 {
		t.Fatal(code)
	}
	for _, bad := range []string{`{"minutes":0}`, `{"minutes":1441}`, `{"minutes":30,"hours":1}`} {
		if code, body := req(t, ts, "POST", "/system/drain", "admin", bad, nil); code != 400 {
			t.Fatal(bad, code, body)
		}
	}
	if code, body := req(t, ts, "POST", "/system/drain", "admin", `{"minutes":30,"exit":true}`, nil); code != 200 || !strings.Contains(body, `"active":true`) || !strings.Contains(body, `"exit":true`) || !strings.Contains(body, `"running":0`) {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "GET", "/system", "viewer", "", nil); code != 200 || !strings.Contains(body, `"drain":{"active":true`) || !strings.Contains(body, `"deadline":"`) {
		t.Fatal(code, body)
	}
	// Reading goes on during the drain.
	if code, _ := req(t, ts, "GET", "/demands", "viewer", "", nil); code != 200 {
		t.Fatal(code)
	}
	if code, _ := req(t, ts, "DELETE", "/system/drain", "requester", "", nil); code != 403 {
		t.Fatal(code)
	}
	if code, body := req(t, ts, "DELETE", "/system/drain", "admin", "", nil); code != 200 || !strings.Contains(body, `"active":false`) {
		t.Fatal(code, body)
	}
	if code, _ := req(t, ts, "DELETE", "/system/drain", "admin", "", nil); code != 409 {
		t.Fatal(code)
	}
	var n int
	if err := s.DB.QueryRow("SELECT count(*) FROM events WHERE kind IN ('drain_started','drain_cancelled')").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}
