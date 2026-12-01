package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.step.sm/crypto/jose"
)

func TestGenerate(t *testing.T) {
	directory := t.TempDir()
	publicPath := filepath.Join(directory, "public.json")
	encryptedPath := filepath.Join(directory, "encrypted.txt")
	passwordPath := filepath.Join(directory, "password.txt")

	if err := generate(publicPath, encryptedPath, passwordPath, false); err != nil {
		t.Fatalf("generate() error = %v", err)
	}
	publicData, err := os.ReadFile(publicPath)
	if err != nil {
		t.Fatal(err)
	}
	encryptedData, err := os.ReadFile(encryptedPath)
	if err != nil {
		t.Fatal(err)
	}
	password, err := os.ReadFile(passwordPath)
	if err != nil {
		t.Fatal(err)
	}

	var public map[string]string
	if err := json.Unmarshal(publicData, &public); err != nil {
		t.Fatal(err)
	}
	if public["kty"] != "EC" || public["crv"] != "P-256" || public["kid"] == "" {
		t.Fatalf("unexpected public JWK: %v", public)
	}
	if _, exists := public["d"]; exists {
		t.Fatal("public JWK contains private key material")
	}

	compact := strings.TrimSpace(string(encryptedData))
	plain, err := jose.Decrypt([]byte(compact), jose.WithPassword([]byte(strings.TrimSpace(string(password)))))
	if err != nil {
		t.Fatalf("decrypt generated JWK: %v", err)
	}
	var private map[string]string
	if err := json.Unmarshal(plain, &private); err != nil {
		t.Fatal(err)
	}
	if private["d"] == "" || private["kid"] != public["kid"] {
		t.Fatalf("unexpected private JWK: %v", private)
	}
	info, err := os.Stat(passwordPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("password mode = %o, want 600", info.Mode().Perm())
	}
}
