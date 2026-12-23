package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	defaultHyMTEndpoint    = "http://127.0.0.1:11435/v1/chat/completions"
	defaultHyMTModel       = "hy-mt2-1.8b"
	defaultHyMTConcurrency = 2
	hyMTPromptPrefix       = "Translate the following text into Chinese. Note that you should only output the translated result without any additional explanation: "
)

// TranslatedEntry caches an auto-translated description alongside its source
// English text so upstream description changes invalidate stale entries.
type TranslatedEntry struct {
	Source string `json:"source"`
	Text   string `json:"text"`
}

func (e TranslatedEntry) isFreshFor(source string) bool {
	return e.Source == source && strings.TrimSpace(e.Text) != ""
}

func (tr *I18n) AutoDescVersion() uint64 {
	return tr.autoDescVer.Load()
}

func (tr *I18n) LoadAutoDescriptions(locale, path string) {
	loaded := loadTranslationCache(path)
	if len(loaded) == 0 {
		return
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if tr.autoDesc[locale] == nil {
		tr.autoDesc[locale] = make(map[string]TranslatedEntry)
	}
	for k, v := range loaded {
		tr.autoDesc[locale][k] = v
	}
	tr.autoDescVer.Add(1)
}

func (tr *I18n) SetAutoDescription(locale, pname, source, text string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if tr.autoDesc[locale] == nil {
		tr.autoDesc[locale] = make(map[string]TranslatedEntry)
	}
	tr.autoDesc[locale][pname] = TranslatedEntry{Source: source, Text: text}
	tr.autoDescVer.Add(1)
}

func (tr *I18n) SnapshotAutoDescriptions(locale string) map[string]TranslatedEntry {
	tr.mu.RLock()
	defer tr.mu.RUnlock()
	src := tr.autoDesc[locale]
	out := make(map[string]TranslatedEntry, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

// MissingAutoDescriptions returns packages lacking both a static description
// override in i18n/<locale>.json and an up-to-date cached auto-translation.
func (tr *I18n) MissingAutoDescriptions(locale string, sections []Section) []Package {
	if locale == "en" {
		return nil
	}
	tr.mu.RLock()
	defer tr.mu.RUnlock()
	cached := tr.autoDesc[locale]
	var missing []Package
	for _, sec := range sections {
		for _, pkg := range sec.Items {
			src := strings.TrimSpace(strVal(pkg.Description))
			if src == "" || tr.staticDescription(locale, pkg.Pname) != "" {
				continue
			}
			if entry, ok := cached[pkg.Pname]; ok && entry.isFreshFor(src) {
				continue
			}
			missing = append(missing, pkg)
		}
	}
	return missing
}

// Describe returns the localized description for pkg, keeping upstream English
// descriptions on the English locale unless upstream provides none.
func (tr *I18n) Describe(locale string, pkg Package) string {
	src := strings.TrimSpace(strVal(pkg.Description))
	if locale == "en" && src != "" {
		return *pkg.Description
	}
	if s := tr.staticDescription(locale, pkg.Pname); s != "" {
		return s
	}
	if locale != "en" && src != "" {
		tr.mu.RLock()
		entry, ok := tr.autoDesc[locale][pkg.Pname]
		tr.mu.RUnlock()
		if ok && entry.isFreshFor(src) {
			return entry.Text
		}
	}
	if src != "" {
		return *pkg.Description
	}
	return tr.T(locale, "card.noDescription", nil)
}

func translationCachePath(locale string) string {
	dir, err := os.UserCacheDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "overview", fmt.Sprintf("translations-%s.json", locale))
}

func loadTranslationCache(path string) map[string]TranslatedEntry {
	out := make(map[string]TranslatedEntry)
	if path == "" {
		return out
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return out
	}
	var parsed map[string]TranslatedEntry
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return out
	}
	for k, v := range parsed {
		if strings.TrimSpace(v.Source) != "" && strings.TrimSpace(v.Text) != "" {
			out[k] = v
		}
	}
	return out
}

func saveTranslationCache(path string, entries map[string]TranslatedEntry) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

var hyMTHTTPClient = &http.Client{
	Transport: &http.Transport{
		DialContext: (&net.Dialer{
			Timeout: 400 * time.Millisecond,
		}).DialContext,
	},
}

func translateWithHyMT(ctx context.Context, endpoint, model, sourceText string) (string, error) {
	src := strings.TrimSpace(sourceText)
	if src == "" {
		return "", nil
	}
	payload := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{
				"role":    "user",
				"content": hyMTPromptPrefix + src,
			},
		},
		"temperature": 0.2,
		"max_tokens":  256,
		"stream":      false,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := hyMTHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("hy-mt2 HTTP %d", resp.StatusCode)
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", err
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("hy-mt2 returned no choices")
	}
	text := strings.TrimSpace(parsed.Choices[0].Message.Content)
	text = strings.Trim(text, `"'`)
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errors.New("hy-mt2 returned blank translation")
	}
	return text, nil
}

func isTransportUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return false
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return opErr.Op == "dial" || !opErr.Timeout()
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return !netErr.Timeout()
	}
	return false
}
