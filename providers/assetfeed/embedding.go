package assetfeed

import (
	"context"

	"github.com/ferro-labs/ai-gateway/providers/core"
	"github.com/ferro-labs/ai-gateway/providers/core/openaicompat"
)

// maxEmbeddingInputs is the most inputs the upstream accepts per request.
const maxEmbeddingInputs = 64

// embeddingBody is AssetFeed's embeddings body: OpenAI-shaped, with
// input_type "query" or "document".
type embeddingBody struct {
	Model          string `json:"model"`
	Input          any    `json:"input"`
	EncodingFormat string `json:"encoding_format,omitempty"`
	Dimensions     *int   `json:"dimensions,omitempty"`
	InputType      string `json:"input_type,omitempty"`
}

// inputType maps the gateway's input_type values (Cohere-style
// "search_query" / "search_document", or the native "query" / "document")
// onto AssetFeed's. Other values are dropped.
func inputType(v string) string {
	switch v {
	case "query", "search_query":
		return "query"
	case "document", "search_document":
		return "document"
	}
	return ""
}

func embeddingTransform(req core.EmbeddingRequest, input any) any {
	return embeddingBody{
		Model:          req.Model,
		Input:          input,
		EncodingFormat: req.EncodingFormat,
		Dimensions:     req.Dimensions,
		InputType:      inputType(req.InputType),
	}
}

// Embed sends an embeddings request. A list longer than 64 inputs is split
// into several upstream requests and the results are merged in input order.
func (p *Provider) Embed(ctx context.Context, req core.EmbeddingRequest) (*core.EmbeddingResponse, error) {
	if err := core.ValidateEmbeddingEncodingFormat(req.EncodingFormat); err != nil {
		return nil, err
	}
	input, err := core.NormalizeEmbeddingInput(req.Input)
	if err != nil {
		return nil, err
	}
	params := openaicompat.EmbeddingParams{
		HTTPClient:    p.httpClient,
		URL:           p.baseURL + "/embeddings",
		Headers:       p.headers(),
		Label:         "assetfeed",
		BodyTransform: embeddingTransform,
	}
	texts, isList := input.([]string)
	if !isList || len(texts) <= maxEmbeddingInputs {
		return openaicompat.PostEmbeddings(ctx, params, req)
	}

	var merged *core.EmbeddingResponse
	for start := 0; start < len(texts); start += maxEmbeddingInputs {
		end := min(start+maxEmbeddingInputs, len(texts))
		chunkReq := req
		chunkReq.Input = texts[start:end]
		resp, err := openaicompat.PostEmbeddings(ctx, params, chunkReq)
		if err != nil {
			return nil, err
		}
		if merged == nil {
			merged = &core.EmbeddingResponse{Object: resp.Object, Model: resp.Model}
		}
		for _, d := range resp.Data {
			d.Index += start
			merged.Data = append(merged.Data, d)
		}
		merged.Usage.PromptTokens += resp.Usage.PromptTokens
		merged.Usage.TotalTokens += resp.Usage.TotalTokens
	}
	return merged, nil
}
