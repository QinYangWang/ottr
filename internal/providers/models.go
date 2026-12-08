package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// modelList is the OpenAI-compatible answer of GET {base}/models: a data
// array of objects that each name a model by id.
type modelList struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
}

// ListModels asks an OpenAI-compatible endpoint for the models it serves, so
// a provider's model can be picked from a list instead of typed. The key is
// sent as a bearer token when the provider has one. An endpoint that answers
// without a data array gets an error.
func ListModels(ctx context.Context, baseURL, apiKey string) ([]string, error) {
	return ListModelsWithHeaders(ctx, baseURL, apiKey, nil)
}

// ListModelsWithHeaders is ListModels with optional custom HTTP headers merged
// over any catalog preset defaults for baseURL.
func ListModelsWithHeaders(ctx context.Context, baseURL, apiKey string, headers map[string]string) ([]string, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return nil, errors.New("the provider has no address")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, Endpoint(base)+"/models", nil)
	if err != nil {
		return nil, err
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	for k, v := range ResolvedHeaders(base, headers) {
		req.Header.Set(k, v)
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the model list could not be fetched: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("the endpoint answered %s", resp.Status)
	}
	var list modelList
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, errors.New("the endpoint did not answer with a model list")
	}
	models := make([]string, 0, len(list.Data))
	for _, m := range list.Data {
		if m.ID != "" {
			models = append(models, m.ID)
		}
	}
	return models, nil
}
