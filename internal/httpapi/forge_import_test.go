package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestForgeImportRequestAcceptsRepoNames(t *testing.T) {
	var req forgeImportRequest
	body := `{"credential_id":"c","remote_org":"ScalaStudios","repos":["Obsidian","other-org/Tool",{"owner":"x","name":"y","private":true}]}`
	if err := decodeJSON(httptest.NewRequest("POST", "/", strings.NewReader(body)), &req); err != nil {
		t.Fatal(err)
	}
	want := []importRepoRef{{"", "Obsidian"}, {"other-org", "Tool"}, {"x", "y"}}
	for i, ref := range req.Repos {
		if ref != want[i] {
			t.Errorf("repos[%d] = %+v, want %+v", i, ref, want[i])
		}
	}
}

func TestDecodeJSONExplainsTypeErrors(t *testing.T) {
	var req forgeCredentialRequest
	err := decodeJSON(httptest.NewRequest("POST", "/", strings.NewReader(`{"name": 5}`)), &req)
	if err == nil || err.Error() != "field name: expected string, got number" {
		t.Fatalf("got %v", err)
	}
	err = decodeJSON(httptest.NewRequest("POST", "/", strings.NewReader(``)), &req)
	if err == nil || err.Error() != "request body is empty" {
		t.Fatalf("got %v", err)
	}
}
