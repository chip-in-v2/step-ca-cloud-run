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
	"reflect"
	"strings"
	"testing"
	"time"

	"go.step.sm/crypto/x509util"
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

func TestSuffixTemplate(t *testing.T) {
	options := suffixOptions("clients.example.com").X509
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		sans    []string
		wantErr string
	}{
		{name: "suffix", sans: []string{"clients.example.com"}},
		{name: "nested subdomains", sans: []string{"a.clients.example.com", "b.a.clients.example.com"}},
		{name: "outside suffix", sans: []string{"other.example.com"}, wantErr: `DNS SAN "other.example.com" is outside "clients.example.com"`},
		{name: "suffix without label boundary", sans: []string{"notclients.example.com"}, wantErr: `DNS SAN "notclients.example.com" is outside "clients.example.com"`},
		{name: "mixed DNS names", sans: []string{"a.clients.example.com", "other.example.com"}, wantErr: `DNS SAN "other.example.com" is outside "clients.example.com"`},
		{name: "IP address", sans: []string{"192.0.2.1"}, wantErr: `SAN "192.0.2.1" is not a DNS name`},
		{name: "email address", sans: []string{"user@clients.example.com"}, wantErr: `SAN "user@clients.example.com" is not a DNS name`},
		{name: "URI", sans: []string{"https://clients.example.com"}, wantErr: `SAN "https://clients.example.com" is not a DNS name`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := x509util.CreateTemplateData("client", tt.sans)
			for name, value := range options.TemplateData {
				data.Set(name, value)
			}
			cert, err := x509util.NewCertificateFromX509(
				&x509.Certificate{PublicKey: &key.PublicKey},
				x509util.WithTemplate(options.Template, data),
			)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("template error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := cert.GetCertificate()
			if !reflect.DeepEqual(got.DNSNames, tt.sans) {
				t.Errorf("DNS names = %v, want %v", got.DNSNames, tt.sans)
			}
			if !reflect.DeepEqual(got.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}) {
				t.Errorf("extended key usage = %v", got.ExtKeyUsage)
			}
		})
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
