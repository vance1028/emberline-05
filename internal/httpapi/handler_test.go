package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ejina/ess-ops/internal/app"
	"github.com/ejina/ess-ops/internal/store"
)

func newTestServer(t *testing.T) (*httptest.Server, *app.Service) {
	t.Helper()
	fc := func() time.Time { return time.Unix(1_700_000_000, 0) }
	st, err := store.New("", fc)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	svc := app.New(st, fc)
	return httptest.NewServer(NewRouter(svc)), svc
}

func do(t *testing.T, srv *httptest.Server, method, path, body, idem string) (int, any) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if idem != "" {
		req.Header.Set("Idempotency-Key", idem)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var out any
	_ = json.Unmarshal(b, &out)
	return resp.StatusCode, out
}

func obj(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("expected object, got %T", v)
	}
	return m
}

func TestHTTPHealth(t *testing.T) {
	srv, _ := newTestServer(t)
	defer srv.Close()
	status, body := do(t, srv, "GET", "/healthz", "", "")
	if status != http.StatusOK || obj(t, body)["status"] != "ok" {
		t.Fatalf("healthz got %d %+v", status, body)
	}
}

func TestHTTPCreateCabinAndList(t *testing.T) {
	srv, _ := newTestServer(t)
	defer srv.Close()
	status, body := do(t, srv, "POST", "/api/cabins", `{"name":"C1","site":"site1"}`, "")
	if status != http.StatusCreated {
		t.Fatalf("create cabin got %d", status)
	}
	cab := obj(t, body)
	if cab["id"] == nil || cab["name"] != "C1" {
		t.Fatalf("create cabin body %+v", cab)
	}
	status, body = do(t, srv, "GET", "/api/cabins", "", "")
	if status != http.StatusOK {
		t.Fatalf("list cabins got %d", status)
	}
	arr, ok := body.([]any)
	if !ok || len(arr) != 1 {
		t.Fatalf("expected one cabin in list, got %+v", body)
	}
}

func TestHTTPIdempotentCreateCabin(t *testing.T) {
	srv, _ := newTestServer(t)
	defer srv.Close()
	_, b1 := do(t, srv, "POST", "/api/cabins", `{"name":"C"}`, "key-1")
	_, b2 := do(t, srv, "POST", "/api/cabins", `{"name":"C2"}`, "key-1")
	if obj(t, b1)["id"] != obj(t, b2)["id"] {
		t.Fatalf("idempotent create must return same id: %v vs %v", obj(t, b1)["id"], obj(t, b2)["id"])
	}
}

func TestHTTPRepairFlow(t *testing.T) {
	srv, _ := newTestServer(t)
	defer srv.Close()
	_, cabBody := do(t, srv, "POST", "/api/cabins", `{"name":"C1"}`, "")
	cabID := obj(t, cabBody)["id"].(string)
	_, partBody := do(t, srv, "POST", "/api/parts", `{"sku":"F","name":"fuse","stock":3,"safety_stock":2}`, "")
	partID := obj(t, partBody)["id"].(string)
	start := time.Unix(1_700_000_000, 0).Format(time.RFC3339)
	end := time.Unix(1_700_003_600, 0).Format(time.RFC3339)
	_, woBody := do(t, srv, "POST", "/api/workorders/alarm", `{"cabin_id":"`+cabID+`","level":"high","findings":"hot"}`, "")
	wo := obj(t, woBody)
	if wo["alarm_level"] != "high" {
		t.Fatalf("alarm level got %+v", wo)
	}
	woID := wo["id"].(string)
	status, woBody := do(t, srv, "POST", "/api/workorders/"+woID+"/dispatch",
		`{"engineer_id":"e1","outage_start":"`+start+`","outage_end":"`+end+`"}`, "")
	if status != http.StatusOK || obj(t, woBody)["state"] != "assigned" {
		t.Fatalf("dispatch got %d %+v", status, woBody)
	}
	_, woBody = do(t, srv, "POST", "/api/workorders/"+woID+"/start-repair",
		`{"part_ids":["`+partID+`"]}`, "")
	if obj(t, woBody)["state"] != "repairing" {
		t.Fatalf("start repair got %+v", woBody)
	}
	_, woBody = do(t, srv, "POST", "/api/workorders/"+woID+"/complete-repair",
		`{"reviewer1":"a","reviewer2":"b","summary":"fixed"}`, "")
	if obj(t, woBody)["state"] != "acceptance_pending" {
		t.Fatalf("complete repair got %+v", woBody)
	}
	_, woBody = do(t, srv, "POST", "/api/workorders/"+woID+"/accept", ``, "")
	if obj(t, woBody)["state"] != "accepted" {
		t.Fatalf("accept got %+v", woBody)
	}
	_, partBody = do(t, srv, "GET", "/api/parts/"+partID, "", "")
	if obj(t, partBody)["stock"].(float64) != 2 {
		t.Fatalf("stock must be consumed to 2, got %+v", partBody)
	}
}

func TestHTTPCabinConflict(t *testing.T) {
	srv, _ := newTestServer(t)
	defer srv.Close()
	_, cabBody := do(t, srv, "POST", "/api/cabins", `{"name":"C1"}`, "")
	cabID := obj(t, cabBody)["id"].(string)
	_, woBody := do(t, srv, "POST", "/api/workorders/inspection", `{"cabin_id":"`+cabID+`"}`, "")
	wo1ID := obj(t, woBody)["id"].(string)
	do(t, srv, "POST", "/api/workorders/"+wo1ID+"/start-inspection", `{"inspector_id":"i1"}`, "")
	_, wo2Body := do(t, srv, "POST", "/api/workorders/inspection", `{"cabin_id":"`+cabID+`"}`, "")
	wo2ID := obj(t, wo2Body)["id"].(string)
	status, body := do(t, srv, "POST", "/api/workorders/"+wo2ID+"/start-inspection", `{"inspector_id":"i2"}`, "")
	if status != http.StatusConflict {
		t.Fatalf("expected 409 conflict, got %d %+v", status, body)
	}
}

func TestHTTPNotFound(t *testing.T) {
	srv, _ := newTestServer(t)
	defer srv.Close()
	status, _ := do(t, srv, "GET", "/api/workorders/missing", "", "")
	if status != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", status)
	}
}
