package github

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCounts(t *testing.T) {
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		if r.Header.Get("Authorization") != "bearer tok" {
			w.WriteHeader(401)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"repository": map[string]any{
			"open": map[string]int{"totalCount": 2}, "merged": map[string]int{"totalCount": 150},
			"closed": map[string]int{"totalCount": 9}, "openIssues": map[string]int{"totalCount": 4},
			"closedIssues": map[string]int{"totalCount": 30},
		}}})
	}))
	defer srv.Close()
	old := Endpoint
	Endpoint = srv.URL
	defer func() { Endpoint = old }()

	gh, err := Counts("acme/widgets", "tok")
	if err != nil {
		t.Fatal(err)
	}
	if gh.PullRequestsMerged != 150 || gh.IssuesClosed != 30 || gh.PullRequestsOpen != 2 {
		t.Errorf("%+v", gh)
	}
	if !strings.Contains(gotBody, `"owner":"acme"`) {
		t.Errorf("request body %s", gotBody)
	}
	if _, err := Counts("acme/widgets", ""); err == nil {
		t.Error("expected an error without a token")
	}
	if _, err := Counts("nope", "tok"); err == nil {
		t.Error("expected an error for a bad repo name")
	}
}
