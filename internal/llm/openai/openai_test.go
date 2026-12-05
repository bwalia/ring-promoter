package openai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/example/ring-promoter/internal/llm"
)

func TestComplete(t *testing.T) {
	var got chatReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("path %s auth %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":" {\"verdict\":\"go\"} "}}]}`)
	}))
	defer srv.Close()
	c := New("groq", srv.URL+"/v1", "m1", "k")
	res, err := c.Complete(context.Background(), llm.Request{System: "sys", Messages: []llm.Message{{Role: "user", Content: "hi"}}, Format: json.RawMessage(`"json"`)})
	if err != nil || res.Text != `{"verdict":"go"}` {
		t.Fatalf("res %q err %v", res.Text, err)
	}
	if got.Model != "m1" || len(got.Messages) != 2 || got.Messages[0].Role != "system" || got.ResponseFormat == nil {
		t.Fatalf("request %+v", got)
	}
	if c.Name() != "groq" {
		t.Fatal(c.Name())
	}
}

func TestUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer srv.Close()
	_, err := New("", srv.URL, "m", "").Complete(context.Background(), llm.Request{})
	if !errors.Is(err, llm.ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
}
