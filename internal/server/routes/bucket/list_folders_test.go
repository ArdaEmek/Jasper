package bucket

import (
	"context"
	"net/http/httptest"
	"s3/internal/database"
	"strings"
	"testing"
)

// listDB returns its text arguments as the token, so a test can see their order.
type listDB struct{ stubDB }

func (listDB) ListObjectsV2(_ context.Context, _ int, prefix, delimiter, continuationToken, startAfter string, _ int) (*database.ListObjectsV2Result, error) {
	return &database.ListObjectsV2Result{
		CommonPrefixes:        []string{"photos/"},
		NextContinuationToken: strings.Join([]string{prefix, delimiter, continuationToken, startAfter}, ","),
		IsTruncated:           true,
	}, nil
}

// ListObjects v1 clients had no NextMarker, so they couldn't continue after a page that ends with a folder.
func TestListFolders(t *testing.T) {
	h := &Handler{db: listDB{}}
	cases := []struct {
		query      string
		want       string
		nextMarker bool
	}{
		{"list-type=2&prefix=p&delimiter=/&continuation-token=t&start-after=s", "<NextContinuationToken>p,/,t,s</NextContinuationToken>", false},
		{"prefix=p&delimiter=/&marker=m", "<NextMarker>p,/,,m</NextMarker>", true},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/bkt?"+c.query, nil)
		r = r.WithContext(context.WithValue(r.Context(), "bucket", &database.Bucket{Id: 1, Name: "bkt"}))
		w := httptest.NewRecorder()
		h.listObjectsHandler(w, r)

		got := w.Body.String()
		for _, want := range []string{c.want, "<CommonPrefixes><Prefix>photos/</Prefix></CommonPrefixes>", "<KeyCount>1</KeyCount>"} {
			if !strings.Contains(strings.Join(strings.Fields(got), ""), want) {
				t.Errorf("%s: want %s, got %s", c.query, want, got)
			}
		}
		if strings.Contains(got, "<NextMarker>") != c.nextMarker {
			t.Errorf("%s: want NextMarker %v, got %s", c.query, c.nextMarker, got)
		}
	}
}
