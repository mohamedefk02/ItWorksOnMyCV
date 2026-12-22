package compiler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type CompileFile struct {
	Path    string `json:"path"`
	Content []byte `json:"content"`
}

type CompileRequest struct {
	Engine    string        `json:"engine"`
	EntryFile string        `json:"entry_file"`
	Files     []CompileFile `json:"files"`
}

type Warning struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
}

type CompileResponse struct {
	Success   bool      `json:"success"`
	Engine    string    `json:"engine"`
	PDF       []byte    `json:"pdf,omitempty"`
	Log       string    `json:"log"`
	PageCount int       `json:"page_count"`
	Warnings  []Warning `json:"warnings"`
	Error     string    `json:"error,omitempty"`
}

// Client calls the isolated LaTeX compiler microservice over internal HTTP.
type Client struct {
	baseURL string
	http    *http.Client
}

func NewClient(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: 60 * time.Second},
	}
}

func (c *Client) Health(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/health", nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("compiler health status %d", resp.StatusCode)
	}
	return nil
}

func (c *Client) Compile(ctx context.Context, reqBody CompileRequest) (CompileResponse, error) {
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return CompileResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/compile", bytes.NewReader(payload))
	if err != nil {
		return CompileResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return CompileResponse{
			Success: false,
			Engine:  reqBody.Engine,
			Error:   fmt.Sprintf("compiler service unreachable: %v", err),
		}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 80*1024*1024))
	if err != nil {
		return CompileResponse{}, err
	}
	var out CompileResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return CompileResponse{}, fmt.Errorf("decode compiler response (%d): %w", resp.StatusCode, err)
	}
	return out, nil
}
