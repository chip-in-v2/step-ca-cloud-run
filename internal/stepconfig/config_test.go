package stepconfig

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBuild(t *testing.T) {
	directory := t.TempDir()
	rootPath := filepath.Join(directory, "root.crt")
	intermediatePath := filepath.Join(directory, "intermediate.crt")
	x5cPath := filepath.Join(directory, "x5c.crt")
	jwkPath := filepath.Join(directory, "jwk.json")
	encryptedKeyPath := filepath.Join(directory, "jwk.jwe")
	writeTestCertificate(t, rootPath)
	writeTestCertificate(t, intermediatePath)
	writeTestCertificate(t, x5cPath)
	if err := os.WriteFile(jwkPath, []byte(`{
		"use":"sig",
		"kty":"EC",
		"kid":"test-key",
		"crv":"P-256",
		"alg":"ES256",
		"x":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"y":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(encryptedKeyPath, []byte("YQ.Yg.Yw.ZA.ZQ\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	config, err := Build(Options{
		RootCertificatePath:         rootPath,
		IntermediateCertificatePath: intermediatePath,
		IntermediateKeyPath:         "/secrets/intermediate.key",
		JWKPublicKeyPath:            jwkPath,
		JWKEncryptedKeyPath:         encryptedKeyPath,
		X5CRootCertificatePath:      x5cPath,
		DatabaseDataSource:          "user:password@tcp(db.example:4000)/?tls=true",
		DatabaseName:                "step_ca",
		DNSSuffix:                   "K8S.Example.COM.",
		ACMEName:                    "acme",
		JWKName:                     "cert-manager",
		X5CName:                     "renewal",
	})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	encoded, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	for _, provisioner := range config.Authority.Provisioners {
		if provisioner.Options == nil {
			t.Fatalf("provisioner %q has no DNS suffix options", provisioner.Name)
		}
		if config.Authority.Provisioners[1].EncryptedKey != "YQ.Yg.Yw.ZA.ZQ" {
			t.Fatal("JWK provisioner is missing encrypted key")
		}
		if got := provisioner.Options.X509.TemplateData["DNSSuffix"]; got != "k8s.example.com" {
			t.Fatalf("provisioner %q DNS suffix = %v", provisioner.Name, got)
		}
	}
	var value map[string]any
	if err := json.Unmarshal(encoded, &value); err != nil {
		t.Fatal(err)
	}
	if _, exists := value["password"]; exists {
		t.Fatal("configuration contains a plaintext password")
	}
}

func TestBuildRejectsPrivateJWK(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jwk.json")
	if err := os.WriteFile(path, []byte(`{"kty":"EC","kid":"private","crv":"P-256","x":"x","y":"y","d":"secret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := readPublicJWK(path)
	if err == nil {
		t.Fatal("readPublicJWK() succeeded with private key material")
	}
}

func TestValidateDNSSuffix(t *testing.T) {
	tests := []struct {
		input   string
		wantErr bool
	}{
		{input: "apps.example.com"},
		{input: "localhost", wantErr: true},
		{input: "*.example.com", wantErr: true},
		{input: "bad..example.com", wantErr: true},
		{input: "-bad.example.com", wantErr: true},
	}
	for _, test := range tests {
		_, err := validateDNSSuffix(test.input)
		if (err != nil) != test.wantErr {
			t.Errorf("validateDNSSuffix(%q) error = %v, wantErr %v", test.input, err, test.wantErr)
		}
	}
}

func writeTestCertificate(t *testing.T, path string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
