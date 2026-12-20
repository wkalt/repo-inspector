package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newRepoServer imitates the repository endpoint: a renamed repository
// redirects to an ID-based URL that reports the current name.
func newRepoServer(t *testing.T) *Client {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/acme/widgets", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"full_name":"acme/widgets"}`)
	})
	mux.HandleFunc("/repos/oldco/widgets", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/repositories/7", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/repositories/7", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"full_name":"acme/widgets"}`)
	})
	mux.HandleFunc("/repos/ACME/Widgets", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"full_name":"acme/widgets"}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return newClient("secret", srv.URL)
}

func TestResolve(t *testing.T) {
	cases := []struct {
		name    string
		repo    string
		want    string
		wantErr string
	}{
		{"current name", "acme/widgets", "acme/widgets", ""},
		{"renamed repository follows the redirect", "oldco/widgets", "acme/widgets", ""},
		{"different capitalization", "ACME/Widgets", "acme/widgets", ""},
		{"missing repository", "acme/nothing", "", "failed to read repository acme/nothing"},
	}
	c := newRepoServer(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := c.Resolve(tc.repo)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestResolveAllDropsDuplicates(t *testing.T) {
	got, err := newRepoServer(t).ResolveAll([]string{"oldco/widgets", "acme/widgets"})
	require.NoError(t, err)
	assert.Equal(t, []string{"acme/widgets"}, got)
}
