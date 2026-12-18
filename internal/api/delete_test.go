package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// DELETE /recipes/{id}: status, exact success body, error shape, JSON header.
// The store from newTestHandler holds Doro Wot (ID 1) and Shiro Wot (ID 2).
func TestDeleteRecipe(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantBody   string // if set, the body must be exactly this
	}{
		{name: "existing recipe", path: "/recipes/1",
			wantStatus: http.StatusOK, wantBody: "{\"deleted\":1}\n"},
		{name: "the other recipe", path: "/recipes/2",
			wantStatus: http.StatusOK, wantBody: "{\"deleted\":2}\n"},
		{name: "missing recipe", path: "/recipes/99",
			wantStatus: http.StatusNotFound},
		{name: "id zero", path: "/recipes/0",
			wantStatus: http.StatusNotFound},
		{name: "negative id", path: "/recipes/-1",
			wantStatus: http.StatusNotFound},
		{name: "non-number id", path: "/recipes/abc",
			wantStatus: http.StatusBadRequest},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			handler := newTestHandler(t) // fresh store per case

			rec := send(handler, "DELETE", tc.path, "")
			body := rec.Body.String()

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %q)", rec.Code, tc.wantStatus, body)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", got)
			}
			if tc.wantBody != "" && body != tc.wantBody {
				t.Errorf("body = %q, want %q", body, tc.wantBody)
			}
			if rec.Code >= 400 {
				var e map[string]string
				if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e["error"] == "" {
					t.Errorf("error body = %q, want {\"error\": \"<message>\"}", body)
				}
			}
		})
	}
}

// After a delete the recipe is really gone: GET gives 404, the list and the
// search no longer show it, and the other recipe is untouched.
func TestDeleteRemovesOnlyThatRecipe(t *testing.T) {
	handler := newTestHandler(t)

	if rec := send(handler, "DELETE", "/recipes/1", ""); rec.Code != http.StatusOK {
		t.Fatalf("delete: status = %d, want 200 (body: %q)", rec.Code, rec.Body.String())
	}

	if rec := send(handler, "GET", "/recipes/1", ""); rec.Code != http.StatusNotFound {
		t.Errorf("GET deleted recipe: status = %d, want 404", rec.Code)
	}
	if rec := send(handler, "GET", "/recipes/2", ""); rec.Code != http.StatusOK {
		t.Errorf("GET other recipe: status = %d, want 200", rec.Code)
	}

	list := send(handler, "GET", "/recipes", "").Body.String()
	if strings.Contains(list, `"id":1`) {
		t.Errorf("list still has recipe 1: %q", list)
	}
	if !strings.Contains(list, `"id":2`) {
		t.Errorf("list lost recipe 2: %q", list)
	}

	search := send(handler, "GET", "/recipes?title=doro", "").Body.String()
	if search != "[]\n" {
		t.Errorf("search for the deleted title = %q, want %q", search, "[]\n")
	}
}

// Deleting the same recipe twice: the first succeeds, the second is a 404
// (the "two open tabs" case).
func TestDeleteSameRecipeTwice(t *testing.T) {
	handler := newTestHandler(t)

	if rec := send(handler, "DELETE", "/recipes/1", ""); rec.Code != http.StatusOK {
		t.Fatalf("first delete: status = %d, want 200", rec.Code)
	}
	if rec := send(handler, "DELETE", "/recipes/1", ""); rec.Code != http.StatusNotFound {
		t.Errorf("second delete: status = %d, want 404 (body: %q)", rec.Code, rec.Body.String())
	}
}

// A new recipe never reuses a deleted recipe's ID.
func TestDeletedIDIsNotReused(t *testing.T) {
	handler := newTestHandler(t)

	send(handler, "DELETE", "/recipes/2", "")
	rec := send(handler, "POST", "/recipes",
		`{"title":"Tibs","price_in_santim":100,"category":"x",
		"steps":[{"task":"Fry","minutes":5}],"ingredients":[{"name":"beef","amount":1}]}`)

	if rec.Code != http.StatusCreated {
		t.Fatalf("create: status = %d, want 201 (body: %q)", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != "/recipes/3" {
		t.Errorf("Location = %q, want /recipes/3 (ID 2 was deleted and must not come back)", got)
	}
}

// Many requests delete the same recipe at the same moment. Exactly one may
// win with 200; every other one must get 404, never 500 and never a second
// 200. Run with -race.
func TestConcurrentDeletesOfOneRecipe(t *testing.T) {
	handler := newTestHandler(t)

	const n = 50
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = send(handler, "DELETE", "/recipes/1", "").Code
		}()
	}
	wg.Wait()

	ok, notFound := 0, 0
	for _, c := range codes {
		switch c {
		case http.StatusOK:
			ok++
		case http.StatusNotFound:
			notFound++
		default:
			t.Errorf("unexpected status %d", c)
		}
	}
	if ok != 1 || notFound != n-1 {
		t.Errorf("got %d × 200 and %d × 404, want 1 × 200 and %d × 404", ok, notFound, n-1)
	}
}
