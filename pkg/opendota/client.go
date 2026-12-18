package opendota

import (
	"bytes"
	"context"
	"doproj/internal/models"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	apiBaseURL      = "https://api.opendota.com"
	ImageCDNBaseURL = "https://cdn.cloudflare.steamstatic.com"
	// Item constants and parsed match details are each well over 1 MiB.
	maxResponseBytes = 32 << 20
)

// ErrRateLimited is returned (wrapped) when OpenDota answers 429; the free
// tier allows 60 requests a minute.
var ErrRateLimited = errors.New("opendota rate limit exceeded")

type OpenDotaClient struct {
	httpClient *http.Client
	baseURL    string
}

func NewOpenDotaClient() *OpenDotaClient {
	return &OpenDotaClient{
		httpClient: &http.Client{Timeout: 15 * time.Second},
		baseURL:    apiBaseURL,
	}
}

func (c *OpenDotaClient) get(ctx context.Context, path string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("request %s: %w", path, err)
	}
	defer response.Body.Close()
	// Read one byte past the limit so an oversized body is reported instead of
	// being silently truncated into invalid JSON.
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if response.StatusCode != http.StatusOK {
		snippet := body
		if len(snippet) > 200 {
			snippet = snippet[:200]
		}
		if response.StatusCode == http.StatusTooManyRequests {
			return nil, fmt.Errorf("%w: %s", ErrRateLimited, bytes.TrimSpace(snippet))
		}
		return nil, fmt.Errorf("opendota status %d: %s", response.StatusCode, bytes.TrimSpace(snippet))
	}
	if len(body) > maxResponseBytes {
		return nil, fmt.Errorf("opendota response for %s exceeds %d bytes", path, maxResponseBytes)
	}
	return body, nil
}

func (c *OpenDotaClient) FetchHeroes(ctx context.Context) ([]models.Hero, error) {
	body, err := c.get(ctx, "/api/constants/heroes")
	if err != nil {
		return nil, err
	}
	var resp FetchHeroesResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode heroes: %w", err)
	}
	mappedHeroes := make([]models.Hero, 0, len(resp))
	for _, hero := range resp {
		if hero.ID == 0 {
			continue
		}
		mappedHeroes = append(mappedHeroes, models.Hero{
			ID:       hero.ID,
			Name:     hero.Name,
			ImageURL: ImageCDNBaseURL + hero.ImageURL,
			Type:     hero.Type,
		})
	}
	return mappedHeroes, nil
}

func (c *OpenDotaClient) FetchItems(ctx context.Context) ([]models.Item, error) {
	body, err := c.get(ctx, "/api/constants/items")
	if err != nil {
		return nil, err
	}
	var resp FetchItemsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode items: %w", err)
	}
	mappedItems := make([]models.Item, 0, len(resp))
	for _, item := range resp {
		if item.ID == 0 {
			continue
		}
		mappedItems = append(mappedItems, models.Item{
			ID:       item.ID,
			Name:     item.Name,
			ImageURL: ImageCDNBaseURL + item.ImageURL,
		})
	}
	return mappedItems, nil
}

func (c *OpenDotaClient) FetchPublicMatches(ctx context.Context, lessThan uint64) ([]models.PublicMatch, error) {
	path := "/api/publicMatches"
	if lessThan > 0 {
		path = fmt.Sprintf("%s?less_than_match_id=%d", path, lessThan)
	}
	body, err := c.get(ctx, path)
	if err != nil {
		return nil, err
	}
	var matches []models.PublicMatch
	if err := json.Unmarshal(body, &matches); err != nil {
		return nil, fmt.Errorf("decode public matches: %w", err)
	}
	return matches, nil
}

func (c *OpenDotaClient) FetchMatchDetails(ctx context.Context, matchID uint64) (*models.MatchDetailsResponse, error) {
	body, err := c.get(ctx, fmt.Sprintf("/api/matches/%d", matchID))
	if err != nil {
		return nil, err
	}
	var matchDetails models.MatchDetailsResponse
	if err := json.Unmarshal(body, &matchDetails); err != nil {
		return nil, fmt.Errorf("decode match %d: %w", matchID, err)
	}
	if matchDetails.MatchID == 0 {
		return nil, fmt.Errorf("opendota match %d was empty", matchID)
	}
	return &matchDetails, nil
}
