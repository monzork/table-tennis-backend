// Package storage uploads files to Supabase Storage over its REST API
// (plain net/http — Storage is just HTTPS, no SDK needed).
package storage

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// SupabaseStorage uploads objects to a single Supabase Storage bucket.
type SupabaseStorage struct {
	baseURL string
	apiKey  string
	bucket  string
	client  *http.Client
}

func NewSupabaseStorage(baseURL, apiKey, bucket string) *SupabaseStorage {
	return &SupabaseStorage{baseURL: baseURL, apiKey: apiKey, bucket: bucket, client: http.DefaultClient}
}

// Upload PUTs data at path into the bucket (upserting on conflict) and
// returns the object's path within the bucket — not a URL. The bucket is
// expected to be private: only this server, holding the service key, reads it.
func (s *SupabaseStorage) Upload(ctx context.Context, path string, data io.Reader, contentType string) (string, error) {
	url := fmt.Sprintf("%s/storage/v1/object/%s/%s", s.baseURL, s.bucket, path)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, data)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("x-upsert", "true")

	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("supabase storage upload failed: %s: %s", resp.Status, body)
	}

	return path, nil
}

// Delete removes the object at path. A missing object counts as deleted.
func (s *SupabaseStorage) Delete(ctx context.Context, path string) error {
	if path == "" {
		return nil
	}
	url := fmt.Sprintf("%s/storage/v1/object/%s/%s", s.baseURL, s.bucket, path)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.apiKey)

	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 300 {
		return nil
	}
	body, _ := io.ReadAll(resp.Body)
	// Supabase reports a missing object as 400 with a "not_found" body.
	if resp.StatusCode == http.StatusNotFound || strings.Contains(string(body), "not_found") {
		return nil
	}
	return fmt.Errorf("supabase storage delete failed: %s: %s", resp.Status, body)
}

// Download fetches an object's raw bytes directly from the bucket using the
// service API key. It is the only way objects are read: no shareable links are
// ever minted.
func (s *SupabaseStorage) Download(ctx context.Context, path string) ([]byte, error) {
	if path == "" {
		return nil, fmt.Errorf("empty object path")
	}
	url := fmt.Sprintf("%s/storage/v1/object/%s/%s", s.baseURL, s.bucket, path)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.apiKey)

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("supabase storage download failed: %s: %s", resp.Status, body)
	}
	return io.ReadAll(resp.Body)
}

// Ping lists at most one object in the bucket. It is a cheap authenticated
// call used to keep a free-tier project from being paused for inactivity.
func (s *SupabaseStorage) Ping(ctx context.Context) error {
	url := fmt.Sprintf("%s/storage/v1/object/list/%s", s.baseURL, s.bucket)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader([]byte(`{"prefix":"","limit":1}`)))
	if err != nil {
		return err
	}
	req.Header.Set("apikey", s.apiKey)
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("supabase storage ping failed: %s", resp.Status)
	}
	return nil
}
