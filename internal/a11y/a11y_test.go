package a11y

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func rules(t *testing.T, doc string) map[string]int {
	t.Helper()
	issues, _, err := Analyse(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, is := range issues {
		out[is.Rule] = is.Count
	}
	return out
}

func TestCleanPagePasses(t *testing.T) {
	got := rules(t, `<!doctype html><html lang="en"><head><title>Shop</title>
<meta name="viewport" content="width=device-width, initial-scale=1"></head><body>
<h1>Shop</h1><h2>Deals</h2>
<img src="a.png" alt="A red mug"><img src="d.png" alt="">
<a href="/cart">Cart</a><a href="/home"><img src="logo.png" alt="Home"></a>
<a href="/x" aria-label="Close"><svg></svg></a>
<button><svg><title>Search</title></svg></button>
<label for="q">Search</label><input id="q" type="search">
<label>Email <input type="email"></label>
<input type="hidden" name="csrf"><input type="submit">
<span id="lbl">Country</span><select aria-labelledby="lbl"></select>
<iframe title="Map" src="/map"></iframe>
<div hidden><img src="x.png"></div>
</body></html>`)
	if len(got) != 0 {
		t.Fatalf("clean page flagged: %v", got)
	}
}

func TestFindsCommonProblems(t *testing.T) {
	got := rules(t, `<html><head><meta name="viewport" content="width=device-width, user-scalable=no"></head><body>
<h1>Hi</h1><h3>Skipped</h3><h4></h4>
<img src="a.png"><img src="b.png">
<a href="/x"></a><a href="/y"><img src="i.png" alt=""></a>
<button></button><button><svg></svg></button>
<input type="text"><textarea></textarea><input type="image" src="go.png">
<label for="d">One</label><input id="d"><input id="d">
<iframe src="/ad"></iframe>
</body></html>`)
	want := map[string]int{
		"html-has-lang": 1, "document-title": 1, "meta-viewport": 1,
		"heading-order": 1, "empty-heading": 1, "image-alt": 2, "link-name": 2,
		"button-name": 2, "label": 2, "input-image-alt": 1, "duplicate-id-aria": 1, "frame-title": 1,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %d, want %d (all: %v)", k, got[k], v, got)
		}
	}
}

func TestBlocksZoom(t *testing.T) {
	for c, want := range map[string]bool{
		"width=device-width, initial-scale=1": false,
		"maximum-scale=1":                     true,
		"maximum-scale=5":                     false,
		"user-scalable=0":                     true,
		"user-scalable=yes":                   false,
	} {
		if got := blocksZoom(c); got != want {
			t.Errorf("blocksZoom(%q) = %v, want %v", c, got, want)
		}
	}
}

func TestCheckCountsBlocking(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<html lang="en"><head><title>x</title></head><body><h1>x</h1><h3>y</h3><img src="a"><button></button></body></html>`))
	}))
	defer srv.Close()
	rep, err := Check(context.Background(), srv.Client(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Blocking != 2 || rep.Total != 3 {
		t.Fatalf("blocking=%d total=%d, want 2 and 3: %+v", rep.Blocking, rep.Total, rep.Issues)
	}
}

func TestCheckRejectsNonHTML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	if _, err := Check(context.Background(), srv.Client(), srv.URL); err == nil {
		t.Fatal("JSON endpoint should not pass as a page")
	}
}
