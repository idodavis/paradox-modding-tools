package workspace

import (
	"bytes"
	"image"
	"image/png"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"paradox-modding-tools/internal/files"
)

func TestService_ServeHTTP(t *testing.T) {
	var sheet bytes.Buffer
	if err := png.Encode(&sheet, image.NewNRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatalf("write a PNG: %v", err)
	}

	service := makeService(t, nil, map[string]string{"gfx/sheet.png": sheet.String(), "gfx/broken.dds": "DDS ", "a.txt": "a"})
	mod := service.ListWorkspaces()[0].Mods[0].Folder

	tests := []struct {
		name      string
		path      string
		query     url.Values
		wantCode  int
		wantSize  image.Point
		wantPlain string
	}{
		{name: "text", path: files.Join(mod, "a.txt"), wantCode: http.StatusOK, wantPlain: "a"},
		{name: "png", path: files.Join(mod, "gfx/sheet.png"), wantCode: http.StatusOK, wantPlain: sheet.String()},
		{
			name: "frame", path: files.Join(mod, "gfx/sheet.png"),
			query:    url.Values{"frame": {"2"}, "width": {"4"}, "height": {"4"}},
			wantCode: http.StatusOK, wantSize: image.Pt(4, 4),
		},
		{
			name: "fit", path: files.Join(mod, "gfx/sheet.png"), query: url.Values{"fit": {"4"}},
			wantCode: http.StatusOK, wantSize: image.Pt(4, 2),
		},
		{name: "broken_texture", path: files.Join(mod, "gfx/broken.dds"), wantCode: http.StatusUnprocessableEntity},
		{name: "missing_file", path: files.Join(mod, "gone.dds"), wantCode: http.StatusNotFound},
		{name: "folder", path: files.Join(mod, "gfx"), wantCode: http.StatusNotFound},
		{name: "no_path", wantCode: http.StatusForbidden},
		{name: "outside", path: filepath.Dir(mod), wantCode: http.StatusForbidden},
		{name: "out_of_the_mod", path: mod + "/../../pmt/config.json", wantCode: http.StatusForbidden},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			query := url.Values{"path": {test.path}}
			maps.Copy(query, test.query)

			answer := httptest.NewRecorder()
			service.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/?"+query.Encode(), nil))
			if answer.Code != test.wantCode {
				t.Fatalf("ServeHTTP(%v) answered %d %q, want %d", query, answer.Code, answer.Body, test.wantCode)
			}
			if test.wantPlain != "" && answer.Body.String() != test.wantPlain {
				t.Errorf("ServeHTTP(%v) = %q, want %q", query, answer.Body, test.wantPlain)
			}
			if test.wantSize != (image.Point{}) {
				picture, err := png.Decode(answer.Body)
				if err != nil || picture.Bounds().Size() != test.wantSize {
					t.Errorf("ServeHTTP(%v) = %v, %v, want a PNG of %v", query, picture, err, test.wantSize)
				}
			}
		})
	}
}

func TestService_ServeHTTPSentBefore(t *testing.T) {
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewNRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatalf("write a PNG: %v", err)
	}

	service := makeService(t, nil, map[string]string{"a.png": picture.String()})
	path := files.Join(service.ListWorkspaces()[0].Mods[0].Folder, "a.png")
	request := httptest.NewRequest(http.MethodGet, "/?fit=4&path="+url.QueryEscape(path), nil)

	first := httptest.NewRecorder()
	service.ServeHTTP(first, request)
	request.Header.Set("If-Modified-Since", first.Header().Get("Last-Modified"))
	last := httptest.NewRecorder()
	service.ServeHTTP(last, request)
	if first.Code != http.StatusOK || last.Code != http.StatusNotModified || last.Body.Len() != 0 {
		t.Errorf("ServeHTTP() answered %d, then %d with %d bytes, want 200, then 304 with none",
			first.Code, last.Code, last.Body.Len())
	}
}
