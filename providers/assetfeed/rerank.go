package assetfeed

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/ferro-labs/ai-gateway/providers/core"
)

// maxRerankDocuments is the most documents the upstream accepts per request.
const maxRerankDocuments = 100

type rerankRequest struct {
	Model     string   `json:"model"`
	Query     string   `json:"query"`
	Documents []string `json:"documents"`
	TopN      *int     `json:"top_n,omitempty"`
}

type rerankResponse struct {
	Results []struct {
		Index          int     `json:"index"`
		RelevanceScore float64 `json:"relevance_score"`
	} `json:"results"`
}

// Rerank ranks documents against a query. At most 100 documents are accepted;
// top_n is clamped to the number of documents.
func (p *Provider) Rerank(ctx context.Context, req core.RerankRequest) (*core.RerankResponse, error) {
	if len(req.Documents) > maxRerankDocuments {
		return nil, core.StatusError(Name, http.StatusBadRequest,
			fmt.Sprintf("too many documents: %d (maximum %d)", len(req.Documents), maxRerankDocuments))
	}
	if req.TopN != nil && *req.TopN < 0 {
		return nil, core.StatusError(Name, http.StatusBadRequest, fmt.Sprintf("top_n must not be negative: %d", *req.TopN))
	}
	body := rerankRequest{Model: req.Model, Query: req.Query, Documents: req.Documents}
	if req.TopN != nil && *req.TopN > 0 {
		n := min(*req.TopN, len(req.Documents))
		body.TopN = &n
	}

	bodyReader, _, release, err := core.JSONBodyReader(body)
	if err != nil {
		return nil, fmt.Errorf("assetfeed: failed to marshal rerank request: %w", err)
	}
	defer release()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/rerank", bodyReader)
	if err != nil {
		return nil, fmt.Errorf("assetfeed: failed to create rerank request: %w", err)
	}
	for k, v := range p.headers() {
		httpReq.Header.Set(k, v)
	}

	httpResp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("assetfeed: rerank request failed: %w", err)
	}
	defer func() { _ = httpResp.Body.Close() }()

	respBody, err := core.ReadResponseBody(httpResp.Body, core.MaxProviderResponseBytes)
	if err != nil {
		return nil, fmt.Errorf("assetfeed: failed to read rerank response: %w", err)
	}
	if httpResp.StatusCode != http.StatusOK {
		return nil, core.APIErrorFromResponse("assetfeed", httpResp, respBody)
	}

	var decoded rerankResponse
	if err := json.Unmarshal(respBody, &decoded); err != nil {
		return nil, fmt.Errorf("assetfeed: failed to decode rerank response: %w", err)
	}
	results := make([]core.RerankResult, len(decoded.Results))
	for i, r := range decoded.Results {
		if r.Index < 0 || r.Index >= len(req.Documents) {
			return nil, fmt.Errorf("assetfeed: rerank response index %d out of range", r.Index)
		}
		results[i] = core.RerankResult{Index: r.Index, RelevanceScore: r.RelevanceScore}
	}
	returnDocs := req.ReturnDocuments != nil && *req.ReturnDocuments
	results, err = core.RankedResults(req.Documents, results, req.TopN, returnDocs)
	if err != nil {
		return nil, err
	}
	return &core.RerankResponse{Results: results, Model: req.Model}, nil
}
