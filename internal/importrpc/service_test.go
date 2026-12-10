package importrpc

import (
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/Kirari04/your_spotify/internal/importservice"
)

func TestUploadTarget(t *testing.T) {
	for _, tc := range []struct {
		query string
		want  importservice.UploadTarget
		ok    bool
	}{
		{"format=privacy", importservice.UploadTarget{Format: "privacy"}, true},
		{"format=full-privacy&files=3&bytes=90", importservice.UploadTarget{Format: "full-privacy", Files: 3, Bytes: 90}, true},
		{"import=12&offset=2", importservice.UploadTarget{ImportID: 12, Offset: 2}, true},
		{"import=12", importservice.UploadTarget{}, false},
		{"import=012&offset=2", importservice.UploadTarget{}, false},
		{"format=privacy&files=-1", importservice.UploadTarget{}, false},
		{"format=privacy&bytes=1e3", importservice.UploadTarget{}, false},
		// Oversized counts stay above the limit instead of overflowing.
		{"format=privacy&files=99999999999&bytes=1", importservice.UploadTarget{Format: "privacy", Files: importservice.MaxFiles + 1, Bytes: 1}, true},
	} {
		got, ok := uploadTarget(httptest.NewRequest("POST", "/api/history-import/upload?"+tc.query, nil))
		if ok != tc.ok || (ok && !reflect.DeepEqual(got, tc.want)) {
			t.Errorf("%s: got %+v, %v; want %+v, %v", tc.query, got, ok, tc.want, tc.ok)
		}
	}
}
