package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"go.step.sm/crypto/jose"
)

const passwordSize = 32

func main() {
	publicPath := flag.String("public", "step-ca/config/jwk-provisioner-public.json", "public JWK output path")
	encryptedPath := flag.String("encrypted-key", "step-ca/config/jwk-provisioner-encrypted-key.txt", "encrypted private JWK output path")
	passwordPath := flag.String("password", "step-ca/config/jwk-provisioner-password.txt", "provisioner password output path")
	force := flag.Bool("force", false, "overwrite existing files")
	flag.Parse()

	if err := generate(*publicPath, *encryptedPath, *passwordPath, *force); err != nil {
		fmt.Fprintln(os.Stderr, "generate JWK:", err)
		os.Exit(1)
	}
	fmt.Printf("wrote public JWK to %s\n", *publicPath)
	fmt.Printf("wrote encrypted JWK to %s\n", *encryptedPath)
	fmt.Printf("wrote step-issuer password to %s\n", *passwordPath)
}

func generate(publicPath, encryptedPath, passwordPath string, force bool) error {
	paths := []string{publicPath, encryptedPath, passwordPath}
	if paths[0] == paths[1] || paths[0] == paths[2] || paths[1] == paths[2] {
		return fmt.Errorf("all output paths must differ")
	}
	if !force {
		for _, path := range paths {
			if _, err := os.Stat(path); err == nil {
				return fmt.Errorf("%s already exists (use -force to replace it)", path)
			} else if !os.IsNotExist(err) {
				return fmt.Errorf("stat %s: %w", path, err)
			}
		}
	}

	jwk, err := jose.GenerateJWK(string(jose.EC), "P-256", "ES256", "sig", "", 0)
	if err != nil {
		return fmt.Errorf("generate P-256 JWK: %w", err)
	}
	jwk.KeyID, err = jose.Thumbprint(jwk)
	if err != nil {
		return fmt.Errorf("generate JWK thumbprint: %w", err)
	}
	jwk.Use = "sig"
	if jwk.Algorithm == "" {
		jwk.Algorithm = "ES256"
	}
	if err := jose.ValidateJWK(jwk); err != nil {
		return fmt.Errorf("validate JWK: %w", err)
	}

	passwordBytes := make([]byte, passwordSize)
	if _, err := rand.Read(passwordBytes); err != nil {
		return fmt.Errorf("generate password: %w", err)
	}
	password := []byte(base64.RawURLEncoding.EncodeToString(passwordBytes))
	encrypted, err := jose.EncryptJWK(jwk, password)
	if err != nil {
		return fmt.Errorf("encrypt JWK: %w", err)
	}
	compact, err := encrypted.CompactSerialize()
	if err != nil {
		return fmt.Errorf("serialize encrypted JWK: %w", err)
	}

	public, err := json.MarshalIndent(jwk.Public(), "", "  ")
	if err != nil {
		return fmt.Errorf("marshal public JWK: %w", err)
	}
	public = append(public, '\n')
	encryptedData := []byte(compact + "\n")
	passwordData := append(password, '\n')

	if err := writeFile(publicPath, public, 0o644); err != nil {
		return err
	}
	if err := writeFile(encryptedPath, encryptedData, 0o644); err != nil {
		_ = os.Remove(publicPath)
		return err
	}
	if err := writeFile(passwordPath, passwordData, 0o600); err != nil {
		_ = os.Remove(publicPath)
		_ = os.Remove(encryptedPath)
		return err
	}
	return nil
}

func writeFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create directory for %s: %w", path, err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
