package kimai

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
)

func TestProjectCommentRejectsUnconfirmedCreation(t *testing.T) {
	for _, tc := range []struct{ body, code string }{
		{`{"message":"Recette","pinned":false}`, "creation_unconfirmed"},
		{`{"id":15,"message":"Recette"}`, "creation_unconfirmed"},
		{`{"id":15,"message":"Autre","pinned":false}`, "write_mismatch"},
		{`{"id":15,"message":"Recette","pinned":true}`, "write_mismatch"},
	} {
		var writes atomic.Int32
		c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/work/api/projects/42/comments" {
				t.Errorf("unexpected request %s %s", r.Method, r.URL)
			}
			writes.Add(1)
			fmt.Fprint(w, tc.body)
		})
		_, err := c.AddProjectComment(t.Context(), 42, "Recette", false)
		assertFailure(t, err, tc.code, false)
		if writes.Load() != 1 {
			t.Errorf("expected a single write, got %d", writes.Load())
		}
	}
}
