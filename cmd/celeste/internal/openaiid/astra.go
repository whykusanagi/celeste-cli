// Package openaiid keeps model identity consistent across request, display and billing paths.
package openaiid

import (
	"strings"
	"time"
)

// https://developers.openai.com/api/docs/models/gpt-6-astra
const (
	Astra        = "gpt-6-astra"
	AstraContext = 1_050_000
	AstraOutput  = 128_000
)

// IsAstra does not grant capabilities to arbitrary GPT-6 variants or aliases.
func IsAstra(model string) bool {
	if strings.EqualFold(model, Astra) {
		return true
	}
	if len(model) != len(Astra)+1+len(time.DateOnly) || !strings.EqualFold(model[:len(Astra)+1], Astra+"-") {
		return false
	}
	_, err := time.Parse(time.DateOnly, model[len(Astra)+1:])
	return err == nil
}
