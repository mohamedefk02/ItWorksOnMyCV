package research

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// SearchResult holds a single grounded web search result.
type SearchResult struct {
	URL       string `json:"url"`
	Title     string `json:"title"`
	Snippet   string `json:"snippet"`
	Publisher string `json:"publisher"`
}

// SearchProvider abstracts web search backends (Tavily, Brave Search, Serper).
type SearchProvider interface {
	Name() string
	Search(ctx context.Context, query string, maxResults int) ([]SearchResult, error)
}

var ErrSearchNotConfigured = errors.New("SEARCH_API_KEY is not configured")

func NewProvider(providerName, apiKey string) SearchProvider {
	apiKey = strings.TrimSpace(apiKey)
	switch strings.ToLower(strings.TrimSpace(providerName)) {
	case "brave":
		return &braveProvider{apiKey: apiKey, http: &http.Client{Timeout: 15 * time.Second}}
	case "serper":
		return &serperProvider{apiKey: apiKey, http: &http.Client{Timeout: 15 * time.Second}}
	default:
		return &tavilyProvider{apiKey: apiKey, http: &http.Client{Timeout: 15 * time.Second}}
	}
}

func hostOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

type tavilyProvider struct {
	apiKey string
	http   *http.Client
}

func (t *tavilyProvider) Name() string { return "tavily" }

func (t *tavilyProvider) Search(ctx context.Context, query string, maxResults int) ([]SearchResult, error) {
	if t.apiKey == "" {
		return nil, ErrSearchNotConfigured
	}
	body, _ := json.Marshal(map[string]any{
		"api_key":     t.apiKey,
		"query":       query,
		"max_results": maxResults,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.tavily.com/search", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := t.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("tavily returned HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Results []struct {
			URL     string `json:"url"`
			Title   string `json:"title"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	out := make([]SearchResult, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		out = append(out, SearchResult{URL: r.URL, Title: r.Title, Snippet: r.Content, Publisher: hostOf(r.URL)})
	}
	return out, nil
}

type braveProvider struct {
	apiKey string
	http   *http.Client
}

func (b *braveProvider) Name() string { return "brave" }

func (b *braveProvider) Search(ctx context.Context, query string, maxResults int) ([]SearchResult, error) {
	if b.apiKey == "" {
		return nil, ErrSearchNotConfigured
	}
	u := fmt.Sprintf("https://api.search.brave.com/res/v1/web/search?q=%s&count=%d", url.QueryEscape(query), maxResults)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Subscription-Token", b.apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := b.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("brave search returned HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Web struct {
			Results []struct {
				URL         string `json:"url"`
				Title       string `json:"title"`
				Description string `json:"description"`
			} `json:"results"`
		} `json:"web"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	out := make([]SearchResult, 0, len(parsed.Web.Results))
	for _, r := range parsed.Web.Results {
		out = append(out, SearchResult{URL: r.URL, Title: r.Title, Snippet: r.Description, Publisher: hostOf(r.URL)})
	}
	return out, nil
}

type serperProvider struct {
	apiKey string
	http   *http.Client
}

func (s *serperProvider) Name() string { return "serper" }

func (s *serperProvider) Search(ctx context.Context, query string, maxResults int) ([]SearchResult, error) {
	if s.apiKey == "" {
		return nil, ErrSearchNotConfigured
	}
	body, _ := json.Marshal(map[string]any{"q": query, "num": maxResults})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://google.serper.dev/search", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-API-KEY", s.apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("serper returned HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Organic []struct {
			Link    string `json:"link"`
			Title   string `json:"title"`
			Snippet string `json:"snippet"`
		} `json:"organic"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	out := make([]SearchResult, 0, len(parsed.Organic))
	for _, r := range parsed.Organic {
		out = append(out, SearchResult{URL: r.Link, Title: r.Title, Snippet: r.Snippet, Publisher: hostOf(r.Link)})
	}
	return out, nil
}
