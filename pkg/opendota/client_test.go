package opendota

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchHeroesRejectsNon200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := NewOpenDotaClient()
	client.baseURL = srv.URL
	_, err := client.FetchHeroes(context.Background())
	if err == nil || !strings.Contains(err.Error(), "500") || errors.Is(err, ErrRateLimited) {
		t.Fatalf("FetchHeroes() error = %v", err)
	}
}

func TestRateLimitIsReportedAsErrRateLimited(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "slow down", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	client := NewOpenDotaClient()
	client.baseURL = srv.URL
	_, err := client.FetchPublicMatches(context.Background(), 0)
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("FetchPublicMatches() error = %v, want ErrRateLimited", err)
	}
}

func TestGetRejectsOversizedBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(make([]byte, maxResponseBytes+10))
	}))
	defer srv.Close()

	client := NewOpenDotaClient()
	client.baseURL = srv.URL
	_, err := client.get(context.Background(), "/big")
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("get() error = %v", err)
	}
}

func TestFetchItemsSkipsEntriesWithoutID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"blink":{"id":1,"dname":"Blink Dagger","img":"/blink.png"},"broken":{"dname":"x"}}`))
	}))
	defer srv.Close()

	client := NewOpenDotaClient()
	client.baseURL = srv.URL
	items, err := client.FetchItems(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != 1 || items[0].ImageURL != ImageCDNBaseURL+"/blink.png" {
		t.Fatalf("items = %+v", items)
	}
}
