package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/providers"
)

// Read the selected profile, without switching its model or sending a prompt.
// Nullable fields distinguish absent metadata from an explicit refusal.
func writeModelLimits(ctx context.Context, out io.Writer, cfg *config.Config, model string) error {
	if model == "" {
		model = cfg.Model
	}
	provider := providers.DetectProvider(cfg.BaseURL)
	status := "unavailable"
	if providers.HasCatalog(provider) {
		_, err := providers.RefreshCatalog(ctx, provider, cfg.BaseURL, cfg.APIKey)
		status = "live"
		if err != nil {
			_, _, _ = providers.CachedCatalog(provider, cfg.BaseURL, cfg.APIKey)
			status = "refresh_failed"
		}
	}
	m, found := providers.ReportedModel(provider, cfg.BaseURL, cfg.APIKey, model)
	if status == "refresh_failed" && found {
		status = "cached_after_error"
	}
	if status == "live" && !found {
		status = "unlisted"
	}
	effective := providers.WithModelDefaults(provider, cfg.BaseURL, model, m)
	window, source := config.ResolveContextLimitSource(cfg.BaseURL, model, cfg.ContextLimit, cfg.APIKey)
	images, imageSource := providers.ResolveImageInput(provider, cfg.BaseURL, model, m.ImageInput, slices.Contains(cfg.ImageInputModels, model))
	report := map[string]any{
		"provider": provider, "model": model, "catalog": status,
		"context_tokens": window, "context_source": source, "reported_context_tokens": nil,
		"max_output_tokens": nil, "tools": effective.Tools, "image_input": images,
		"image_input_source": imageSource, "reported_image_input": m.ImageInput,
		"multiple_images": m.MultipleImages, "reasoning": effective.Reasoning,
	}
	if m.ContextTokens > 0 {
		report["reported_context_tokens"] = m.ContextTokens
	}
	if effective.OutputTokens > 0 {
		report["max_output_tokens"] = effective.OutputTokens
		report["max_output_source"] = "catalog"
		if m.OutputTokens == 0 {
			report["max_output_source"] = "model default"
		}
	}
	if m.Reasoning == nil && effective.Reasoning != nil {
		report["reasoning_source"] = "model default"
	}
	if m.Tools == nil && effective.Tools != nil {
		report["tools_source"] = "model default"
	}
	if err := json.NewEncoder(out).Encode(report); err != nil {
		return err
	}
	if status == "refresh_failed" || status == "cached_after_error" || status == "unlisted" {
		return fmt.Errorf("live model information unavailable (%s)", status)
	}
	return nil
}
