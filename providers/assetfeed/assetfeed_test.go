package assetfeed

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ferro-labs/ai-gateway/providers/core"
)

func TestSupportsModel(t *testing.T) {
	p, _ := New("k", "")
	if !p.SupportsModel("assetfeed/assetfeed-embed-v1") || p.SupportsModel("gpt-4o") {
		t.Fatal("SupportsModel should match only assetfeed/ ids")
	}
}

func TestCompleteIsNotSupported(t *testing.T) {
	p, _ := New("k", "")
	_, err := p.Complete(context.Background(), core.Request{Model: "assetfeed/assetfeed-embed-v1"})
	if core.ParseStatusCode(err) != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501 (err=%v)", core.ParseStatusCode(err), err)
	}
}

func TestEmbed(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("path=%q auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"object":"list","model":"assetfeed/assetfeed-embed-v1","data":[{"object":"embedding","index":0,"embedding":[0.1,0.2]}],"usage":{"prompt_tokens":3,"total_tokens":3}}`))
	}))
	defer srv.Close()

	p, err := New("test-key", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	dims := 256
	resp, err := p.Embed(context.Background(), core.EmbeddingRequest{
		Model: "assetfeed/assetfeed-embed-v1", Input: "hello", Dimensions: &dims, InputType: "search_query",
	})
	if err != nil {
		t.Fatalf("Embed() error: %v", err)
	}
	if len(resp.Data) != 1 || len(resp.Data[0].Embedding) != 2 || resp.Usage.TotalTokens != 3 {
		t.Errorf("unexpected response: %+v", resp)
	}
	if got["input_type"] != "query" || got["dimensions"] != float64(256) || got["input"] != "hello" {
		t.Errorf("request body = %v", got)
	}
}

func TestEmbedSplitsLargeInputs(t *testing.T) {
	var sizes []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input     []string `json:"input"`
			InputType string   `json:"input_type"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		sizes = append(sizes, len(body.Input))
		if body.InputType != "document" {
			t.Errorf("input_type = %q, want document", body.InputType)
		}
		items := make([]string, 0, len(body.Input))
		for i := range body.Input {
			items = append(items, fmt.Sprintf(`{"object":"embedding","index":%d,"embedding":[%s]}`, i, body.Input[i]))
		}
		_, _ = fmt.Fprintf(w, `{"object":"list","data":[%s],"usage":{"prompt_tokens":%d,"total_tokens":%d}}`, strings.Join(items, ","), len(body.Input), len(body.Input))
	}))
	defer srv.Close()

	p, _ := New("k", srv.URL)
	inputs := make([]string, 130)
	for i := range inputs {
		inputs[i] = fmt.Sprint(i)
	}
	resp, err := p.Embed(context.Background(), core.EmbeddingRequest{Model: "m", Input: inputs, InputType: "search_document"})
	if err != nil {
		t.Fatalf("Embed() error: %v", err)
	}
	if fmt.Sprint(sizes) != "[64 64 2]" {
		t.Errorf("batch sizes = %v, want [64 64 2]", sizes)
	}
	if len(resp.Data) != 130 || resp.Usage.TotalTokens != 130 {
		t.Fatalf("merged %d items, %d tokens", len(resp.Data), resp.Usage.TotalTokens)
	}
	for i, d := range resp.Data {
		if d.Index != i || d.Embedding[0] != float64(i) {
			t.Fatalf("item %d = %+v", i, d)
		}
	}
}

func TestRerank(t *testing.T) {
	var got rerankRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rerank" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("path=%q auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"results":[{"index":0,"relevance_score":0.2},{"index":1,"relevance_score":0.9}]}`))
	}))
	defer srv.Close()

	p, _ := New("test-key", srv.URL)
	topN, ret := 50, true
	resp, err := p.Rerank(context.Background(), core.RerankRequest{
		Model: "assetfeed/assetfeed-rerank-v1", Query: "q", Documents: []string{"a", "b"}, TopN: &topN, ReturnDocuments: &ret,
	})
	if err != nil {
		t.Fatalf("Rerank() error: %v", err)
	}
	if got.TopN == nil || *got.TopN != 2 {
		t.Errorf("top_n sent = %v, want clamped to 2", got.TopN)
	}
	if len(resp.Results) != 2 || resp.Results[0].Index != 1 || resp.Results[0].Document == nil || resp.Results[0].Document.Text != "b" {
		t.Errorf("results = %+v", resp.Results)
	}
}

func TestRerankTooManyDocuments(t *testing.T) {
	p, _ := New("k", "http://127.0.0.1:1")
	_, err := p.Rerank(context.Background(), core.RerankRequest{Model: "m", Query: "q", Documents: make([]string, 101)})
	if core.ParseStatusCode(err) != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (err=%v)", core.ParseStatusCode(err), err)
	}
}

func TestRerankNegativeTopN(t *testing.T) {
	p, _ := New("k", "http://127.0.0.1:1")
	n := -1
	_, err := p.Rerank(context.Background(), core.RerankRequest{Model: "m", Query: "q", Documents: []string{"a"}, TopN: &n})
	if core.ParseStatusCode(err) != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (err=%v)", core.ParseStatusCode(err), err)
	}
}

func TestUpstreamErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = w.Write([]byte(`{"error":{"message":"insufficient credits"}}`))
	}))
	defer srv.Close()
	p, _ := New("k", srv.URL)
	_, err := p.Embed(context.Background(), core.EmbeddingRequest{Model: "m", Input: "x"})
	if core.ParseStatusCode(err) != http.StatusPaymentRequired {
		t.Errorf("embed status = %d, want 402", core.ParseStatusCode(err))
	}
	_, err = p.Rerank(context.Background(), core.RerankRequest{Model: "m", Query: "q", Documents: []string{"d"}})
	if core.ParseStatusCode(err) != http.StatusPaymentRequired {
		t.Errorf("rerank status = %d, want 402", core.ParseStatusCode(err))
	}
}
