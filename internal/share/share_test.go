package share

import (
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestPictureForAnyNumberOfGraves(t *testing.T) {
	for _, n := range []int{1, 5, 60} {
		var s []Stone
		for i := 0; i < n; i++ {
			s = append(s, Stone{Name: fmt.Sprintf("a-really-long-project-name-that-never-ends-%d", i), Dates: "Jan 2020 - Mar 2024",
				Words: "日本語 and a message so long that it can't possibly fit on one small stone", Cause: "Old age"})
		}
		path := filepath.Join(t.TempDir(), "x.png")
		if err := PNG(path, s, "summary", ""); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := png.Decode(f); err != nil {
			t.Error(err)
		}
		f.Close()
		if PNG(path, s, "", "") == nil {
			t.Error("overwrote an existing file")
		}
	}
}

func TestUpload(t *testing.T) {
	pic := filepath.Join(t.TempDir(), "x.png")
	if err := os.WriteFile(pic, []byte("picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "good" {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"success":false}`)
			return
		}
		if r.FormValue("image") != "cGljdHVyZQ==" || r.FormValue("expiration") != "" || r.URL.Query().Has("expiration") {
			t.Error("wrong upload, or it was set to expire")
		}
		fmt.Fprint(w, `{"success":true,"data":{"url_viewer":"https://ibb.co/x"}}`)
	}))
	defer srv.Close()
	defer func(old string) { endpoint = old }(endpoint)
	endpoint = srv.URL
	if link, err := Upload(pic, "good"); err != nil || link != "https://ibb.co/x" {
		t.Errorf("%q %v", link, err)
	}
	if _, err := Upload(pic, "bad"); err == nil {
		t.Error("a rejected upload was reported as fine")
	}
}

func TestStyles(t *testing.T) {
	if os.Getenv("STYLES_DIR") == "" && testing.Short() {
		t.Skip()
	}
	dir := os.Getenv("STYLES_DIR") // set it to keep the pictures
	if dir == "" {
		dir = t.TempDir()
	}
	for _, style := range Styles {
		t.Run(style, func(t *testing.T) {
			t.Parallel()
			var s []Stone
			for i := 0; i < 9; i++ {
				s = append(s, Stone{Name: fmt.Sprintf("todo-app-v%d", i), Dates: "Jan - Mar 2024", Words: "final fix (real)", Cause: "Old age", Stack: "Go"})
			}
			if err := PNG(filepath.Join(dir, style+".png"), s, "9 graves.", style); err != nil {
				t.Fatal(err)
			}
		})
	}
	if PNG(filepath.Join(dir, "x.png"), nil, "", "disco") == nil {
		t.Error("drew an unknown style")
	}
}
