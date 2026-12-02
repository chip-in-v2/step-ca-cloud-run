package stepconfig

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"unicode"
)

type Options struct {
	RootCertificatePath         string
	IntermediateCertificatePath string
	IntermediateKeyPath         string
	JWKPublicKeyPath            string
	JWKEncryptedKeyPath         string
	X5CRootCertificatePath      string
	DatabaseDataSource          string
	DatabaseName                string
	DNSSuffix                   string
	ACMEName                    string
	JWKName                     string
	X5CName                     string
}

type Config struct {
	Root      string          `json:"root"`
	Crt       string          `json:"crt"`
	Key       string          `json:"key"`
	Address   string          `json:"address"`
	DNSNames  []string        `json:"dnsNames"`
	Logger    loggerConfig    `json:"logger"`
	Database  databaseConfig  `json:"db"`
	Authority authorityConfig `json:"authority"`
	TLS       tlsConfig       `json:"tls"`
	CRL       crlConfig       `json:"crl"`
}

type loggerConfig struct {
	Format string `json:"format"`
}

type databaseConfig struct {
	Type       string `json:"type"`
	DataSource string `json:"dataSource"`
	Database   string `json:"database"`
}

type authorityConfig struct {
	DisableIssuedAtCheck bool                `json:"disableIssuedAtCheck"`
	Claims               x509Claims          `json:"claims"`
	Provisioners         []provisionerConfig `json:"provisioners"`
}

type x509Claims struct {
	MinTLSCertDuration      string `json:"minTLSCertDuration"`
	MaxTLSCertDuration      string `json:"maxTLSCertDuration"`
	DefaultTLSCertDuration  string `json:"defaultTLSCertDuration"`
	DisableRenewal          bool   `json:"disableRenewal"`
	AllowRenewalAfterExpiry bool   `json:"allowRenewalAfterExpiry"`
}

type provisionerConfig struct {
	Type         string          `json:"type"`
	Name         string          `json:"name"`
	Key          json.RawMessage `json:"key,omitempty"`
	Roots        []byte          `json:"roots,omitempty"`
	Challenges   []string        `json:"challenges,omitempty"`
	Claims       *x509Claims     `json:"claims,omitempty"`
	ForceCN      bool            `json:"forceCN,omitempty"`
	Options      *optionsConfig  `json:"options,omitempty"`
	EncryptedKey string          `json:"encryptedKey,omitempty"`
}

type optionsConfig struct {
	X509 x509Options `json:"x509"`
}

type x509Options struct {
	Template     string         `json:"template"`
	TemplateData map[string]any `json:"templateData"`
}

type tlsConfig struct {
	MinVersion float64 `json:"minVersion"`
	MaxVersion float64 `json:"maxVersion"`
}

type crlConfig struct {
	Enabled bool `json:"enabled"`
}

func Build(options Options) (Config, error) {
	suffix, err := validateDNSSuffix(options.DNSSuffix)
	if err != nil {
		return Config{}, err
	}
	if options.DatabaseDataSource == "" {
		return Config{}, errors.New("DB_DATA_SOURCE is required")
	}
	if options.DatabaseName == "" {
		return Config{}, errors.New("DB_NAME is required")
	}
	if err := validateFile(options.RootCertificatePath, "root certificate"); err != nil {
		return Config{}, err
	}
	if err := validateFile(options.IntermediateCertificatePath, "intermediate certificate"); err != nil {
		return Config{}, err
	}
	jwk, err := readPublicJWK(options.JWKPublicKeyPath)
	if err != nil {
		return Config{}, err
	}
	encryptedKey, err := readEncryptedJWK(options.JWKEncryptedKeyPath)
	if err != nil {
		return Config{}, err
	}
	x5cRoots, err := readPEMCertificateBundle(options.X5CRootCertificatePath)
	if err != nil {
		return Config{}, err
	}
	for name, value := range map[string]string{
		"intermediate key": options.IntermediateKeyPath,
		"ACME provisioner": options.ACMEName,
		"JWK provisioner":  options.JWKName,
		"X5C provisioner":  options.X5CName,
	} {
		if strings.TrimSpace(value) == "" {
			return Config{}, fmt.Errorf("%s is required", name)
		}
	}

	return Config{
		Root:     options.RootCertificatePath,
		Crt:      options.IntermediateCertificatePath,
		Key:      options.IntermediateKeyPath,
		Address:  ":9000",
		DNSNames: []string{"localhost"},
		Logger:   loggerConfig{Format: "json"},
		Database: databaseConfig{
			Type:       "mysql",
			DataSource: options.DatabaseDataSource,
			Database:   options.DatabaseName,
		},
		Authority: authorityConfig{
			Claims: x509Claims{
				MinTLSCertDuration:      "5m",
				MaxTLSCertDuration:      "2160h",
				DefaultTLSCertDuration:  "24h",
				DisableRenewal:          false,
				AllowRenewalAfterExpiry: false,
			},
			Provisioners: []provisionerConfig{
				{
					Type:       "ACME",
					Name:       options.ACMEName,
					Challenges: []string{"http-01", "dns-01"},
					Options:    suffixOptions(suffix),
				},
				{
					Type:         "JWK",
					Name:         options.JWKName,
					Key:          jwk,
					EncryptedKey: encryptedKey,
					Options:      suffixOptions(suffix),
				},
				{
					Type:  "X5C",
					Name:  options.X5CName,
					Roots: x5cRoots,
					Claims: &x509Claims{
						MinTLSCertDuration:      "5m",
						MaxTLSCertDuration:      "2160h",
						DefaultTLSCertDuration:  "24h",
						DisableRenewal:          false,
						AllowRenewalAfterExpiry: false,
					},
					Options: suffixOptions(suffix),
				},
			},
		},
		TLS: tlsConfig{MinVersion: 1.2, MaxVersion: 1.3},
		CRL: crlConfig{Enabled: false},
	}, nil
}

func suffixOptions(suffix string) *optionsConfig {
	return &optionsConfig{
		X509: x509Options{
			Template: `{{- range .SANs -}}
{{- if ne .Type "dns" -}}{{ fail (printf "SAN %q is not a DNS name" .Value) }}{{- end -}}
{{- if and (ne .Value $.DNSSuffix) (not (hasSuffix (printf ".%s" $.DNSSuffix) .Value)) -}}{{ fail (printf "DNS SAN %q is outside %q" .Value $.DNSSuffix) }}{{- end -}}
{{- end -}}
{
	"subject": {{ toJson .Subject }},
	"sans": {{ toJson .SANs }},
{{- if typeIs "*rsa.PublicKey" .Insecure.CR.PublicKey }}
	"keyUsage": ["keyEncipherment", "digitalSignature"],
{{- else }}
	"keyUsage": ["digitalSignature"],
{{- end }}
	"extKeyUsage": ["serverAuth", "clientAuth"]
}`,
			TemplateData: map[string]any{
				"DNSSuffix": suffix,
			},
		},
	}
}

func ReverseProxy(upstream *url.URL) (http.Handler, error) {
	if upstream == nil || upstream.Scheme != "https" {
		return nil, errors.New("step-ca upstream must be an HTTPS URL")
	}
	hostname := upstream.Hostname()
	if hostname != "127.0.0.1" && hostname != "::1" && hostname != "localhost" {
		return nil, fmt.Errorf("step-ca upstream must use a loopback address, got %q", hostname)
	}

	proxy := httputil.NewSingleHostReverseProxy(upstream)
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("default HTTP transport has an unexpected type")
	}
	proxy.Transport = transport.Clone()
	proxy.Transport.(*http.Transport).TLSClientConfig = &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, // The gateway connects only to the local step-ca process.
	}
	proxy.FlushInterval = -1
	proxy.ErrorLog = nil
	return proxy, nil
}

func validateDNSSuffix(suffix string) (string, error) {
	suffix = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(suffix)), ".")
	if suffix == "" {
		return "", errors.New("CERTIFICATE_DNS_SUFFIX is required")
	}
	labels := strings.Split(suffix, ".")
	if len(labels) < 2 {
		return "", fmt.Errorf("CERTIFICATE_DNS_SUFFIX %q must contain at least two labels", suffix)
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return "", fmt.Errorf("CERTIFICATE_DNS_SUFFIX %q contains an invalid label", suffix)
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return "", fmt.Errorf("CERTIFICATE_DNS_SUFFIX %q contains an invalid label", suffix)
		}
		for _, r := range label {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' {
				return "", fmt.Errorf("CERTIFICATE_DNS_SUFFIX %q must contain only ASCII DNS labels", suffix)
			}
			if r > unicode.MaxASCII {
				return "", fmt.Errorf("CERTIFICATE_DNS_SUFFIX %q must contain only ASCII DNS labels", suffix)
			}
		}
	}
	return suffix, nil
}

func validateFile(path, description string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("%s path is required", description)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("read %s %q: %w", description, path, err)
	}
	if info.IsDir() {
		return fmt.Errorf("%s %q is a directory", description, path)
	}
	return nil
}

func readPublicJWK(path string) (json.RawMessage, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read JWK public key %q: %w", path, err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, fmt.Errorf("parse JWK public key %q: %w", path, err)
	}
	for _, required := range []string{"kty", "kid", "crv", "x", "y"} {
		if len(fields[required]) == 0 {
			return nil, fmt.Errorf("JWK public key %q is missing %q", path, required)
		}
	}
	if _, private := fields["d"]; private {
		return nil, fmt.Errorf("JWK public key %q contains private key material", path)
	}
	compact, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("marshal JWK public key %q: %w", path, err)
	}
	return compact, nil
}

func readPEMCertificateBundle(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read X5C root certificate %q: %w", path, err)
	}
	rest := data
	count := 0
	for {
		block, remaining := pem.Decode(rest)
		if block == nil {
			break
		}
		rest = remaining
		if block.Type != "CERTIFICATE" {
			continue
		}
		if _, err := x509.ParseCertificate(block.Bytes); err != nil {
			return nil, fmt.Errorf("parse X5C root certificate %q: %w", path, err)
		}
		count++
	}
	if count == 0 {
		return nil, fmt.Errorf("X5C root certificate %q contains no PEM certificates", path)
	}
	return data, nil
}

func readEncryptedJWK(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read encrypted JWK %q: %w", path, err)
	}
	compact := strings.TrimSpace(string(data))
	parts := strings.Split(compact, ".")
	if len(parts) != 5 {
		return "", fmt.Errorf("encrypted JWK %q is not a compact JWE", path)
	}
	for i, part := range parts {
		if part == "" {
			return "", fmt.Errorf("encrypted JWK %q has an empty JWE segment %d", path, i+1)
		}
		if _, err := base64.RawURLEncoding.DecodeString(part); err != nil {
			return "", fmt.Errorf("encrypted JWK %q has an invalid JWE segment %d: %w", path, i+1, err)
		}
	}
	return compact, nil
}
