package gemini

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/genai"
)

//go:embed prompts/*/*.txt
var promptFS embed.FS

var ErrNotConfigured = errors.New("GEMINI_API_KEY is not configured")

// Client wraps the official Google Gemini Go SDK with retries, prompt versioning, and usage logging.
type Client struct {
	apiKey         string
	modelFast      string
	modelReasoning string
	db             *pgxpool.Pool
}

type GenerateJSONRequest struct {
	UserID        *uuid.UUID
	ApplicationID *uuid.UUID
	TaskType      string
	PromptVersion string
	ModelTier     string // "fast" | "reasoning"
	SystemPrompt  string
	UserPrompt    string
	InlineData    []InlineAttachment
}

type InlineAttachment struct {
	MIMEType string
	Data     []byte
}

func NewClient(apiKey, modelFast, modelReasoning string, pool *pgxpool.Pool) *Client {
	if modelFast == "" {
		modelFast = "gemini-2.5-flash"
	}
	if modelReasoning == "" {
		modelReasoning = "gemini-2.5-pro"
	}
	return &Client{
		apiKey:         strings.TrimSpace(apiKey),
		modelFast:      modelFast,
		modelReasoning: modelReasoning,
		db:             pool,
	}
}

func (c *Client) Configured() bool {
	return c.apiKey != ""
}

// LoadPrompt reads a versioned embedded prompt file.
func LoadPrompt(task, version string) (string, error) {
	b, err := promptFS.ReadFile(fmt.Sprintf("prompts/%s/%s.txt", task, version))
	if err != nil {
		return "", fmt.Errorf("load prompt %s/%s: %w", task, version, err)
	}
	return string(b), nil
}

// GenerateJSON calls Gemini expecting structured JSON output, retries transient errors, and logs usage.
func (c *Client) GenerateJSON(ctx context.Context, req GenerateJSONRequest, target any) error {
	if !c.Configured() {
		return ErrNotConfigured
	}
	model := c.modelFast
	if req.ModelTier == "reasoning" {
		model = c.modelReasoning
	}
	if req.PromptVersion == "" {
		req.PromptVersion = "v1"
	}

	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:  c.apiKey,
		Backend: genai.BackendGeminiAPI,
	})
	if err != nil {
		return fmt.Errorf("create genai client: %w", err)
	}

	parts := make([]*genai.Part, 0, 1+len(req.InlineData))
	for _, att := range req.InlineData {
		parts = append(parts, genai.NewPartFromBytes(att.Data, att.MIMEType))
	}
	parts = append(parts, genai.NewPartFromText(req.UserPrompt))

	contents := []*genai.Content{
		genai.NewContentFromParts(parts, genai.RoleUser),
	}
	cfg := &genai.GenerateContentConfig{
		ResponseMIMEType: "application/json",
		Temperature:      genai.Ptr(float32(0.1)),
	}
	if req.SystemPrompt != "" {
		cfg.SystemInstruction = genai.NewContentFromText(req.SystemPrompt, genai.RoleUser)
	}

	start := time.Now()
	var resp *genai.GenerateContentResponse
	var lastErr error

	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(math.Pow(2, float64(attempt))) * 500 * time.Millisecond
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		callCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		resp, lastErr = client.Models.GenerateContent(callCtx, model, contents, cfg)
		cancel()
		if lastErr == nil {
			break
		}
		if !isRetryable(lastErr) {
			break
		}
	}

	latency := int(time.Since(start).Milliseconds())
	var inTok, outTok int
	if resp != nil && resp.UsageMetadata != nil {
		inTok = int(resp.UsageMetadata.PromptTokenCount)
		outTok = int(resp.UsageMetadata.CandidatesTokenCount)
	}

	if lastErr != nil {
		c.logUsage(ctx, req, model, inTok, outTok, latency, "failed", lastErr.Error())
		return fmt.Errorf("gemini %s failed: %w", req.TaskType, lastErr)
	}

	raw := stripJSONFence(strings.TrimSpace(resp.Text()))
	if err := json.Unmarshal([]byte(raw), target); err != nil {
		c.logUsage(ctx, req, model, inTok, outTok, latency, "failed", "malformed JSON: "+err.Error())
		return fmt.Errorf("gemini %s returned invalid JSON: %w", req.TaskType, err)
	}

	c.logUsage(ctx, req, model, inTok, outTok, latency, "succeeded", "")
	return nil
}

func isRetryable(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "429") ||
		strings.Contains(msg, "rate limit") ||
		strings.Contains(msg, "quota") ||
		strings.Contains(msg, "503") ||
		strings.Contains(msg, "500") ||
		strings.Contains(msg, "unavailable") ||
		strings.Contains(msg, "deadline")
}

func stripJSONFence(s string) string {
	if strings.HasPrefix(s, "```") {
		if idx := strings.IndexByte(s, '\n'); idx != -1 {
			s = s[idx+1:]
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	}
	return strings.TrimSpace(s)
}

func estimateCostUSD(model string, inputTokens, outputTokens int) float64 {
	// Conservative approximate pricing per 1M tokens for observability only.
	inRate, outRate := 0.15, 0.60
	if strings.Contains(strings.ToLower(model), "pro") {
		inRate, outRate = 1.25, 5.00
	}
	return (float64(inputTokens)/1_000_000.0)*inRate + (float64(outputTokens)/1_000_000.0)*outRate
}

func (c *Client) logUsage(ctx context.Context, req GenerateJSONRequest, model string, inTok, outTok, latencyMs int, status, errMsg string) {
	if c.db == nil {
		return
	}
	logCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	var errPtr *string
	if errMsg != "" {
		errPtr = &errMsg
	}
	_, _ = c.db.Exec(logCtx, `
		INSERT INTO ai_usage_logs
			(user_id, application_id, task_type, model, prompt_version, input_tokens, output_tokens, latency_ms, estimated_cost_usd, status, error_message)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
	`, req.UserID, req.ApplicationID, req.TaskType, model, req.PromptVersion, inTok, outTok, latencyMs, estimateCostUSD(model, inTok, outTok), status, errPtr)
}
