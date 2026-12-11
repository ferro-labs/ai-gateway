// Package assetfeed provides a client for the AssetFeed models API
// (embeddings and reranking).
package assetfeed

import (
	"context"
	"net/http"
	"strings"

	providerhttp "github.com/ferro-labs/ai-gateway/internal/httpclient"
	"github.com/ferro-labs/ai-gateway/providers/core"
)

const (
	// Name is the canonical identifier for the AssetFeed provider.
	// Re-exported as providers.NameAssetFeed in providers/names.go.
	Name           = "assetfeed"
	defaultBaseURL = "https://api.assetfeed.com/api/v1/models"
)

// Provider implements core.Provider for AssetFeed. It serves embeddings and
// reranking only; chat completions are not offered by the upstream.
type Provider struct {
	name       string
	apiKey     string
	baseURL    string
	httpClient *http.Client
}

// Compile-time interface assertions.
var (
	_ core.Provider          = (*Provider)(nil)
	_ core.EmbeddingProvider = (*Provider)(nil)
	_ core.RerankProvider    = (*Provider)(nil)
)

// New creates a new AssetFeed provider.
func New(apiKey, baseURL string) (*Provider, error) {
	baseURL, err := core.ResolveAPIRoot(Name, baseURL, defaultBaseURL)
	if err != nil {
		return nil, err
	}
	return &Provider{
		name:       Name,
		apiKey:     apiKey,
		baseURL:    baseURL,
		httpClient: providerhttp.ForProvider(Name),
	}, nil
}

// Name implements core.Provider.
func (p *Provider) Name() string { return p.name }

// SupportsModel returns true for AssetFeed model ids ("assetfeed/...").
func (p *Provider) SupportsModel(model string) bool {
	return strings.HasPrefix(model, "assetfeed/")
}

// Complete implements core.Provider. AssetFeed has no chat endpoint.
func (p *Provider) Complete(_ context.Context, _ core.Request) (*core.Response, error) {
	return nil, core.StatusError(Name, http.StatusNotImplemented, "chat completions are not supported; use embeddings or rerank")
}

func (p *Provider) headers() map[string]string {
	return map[string]string{"Authorization": "Bearer " + p.apiKey, "Content-Type": "application/json"}
}
