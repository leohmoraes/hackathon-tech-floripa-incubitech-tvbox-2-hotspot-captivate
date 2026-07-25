package config

import (
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	Port           string
	TLSPort        string
	PublicHTTPSURL string
	ForceHTTPSForm bool
	DBPath         string
	UploadsDir     string
	TemplatesDir   string
	StaticDir      string
	CertsDir       string
	BaseDir        string
	CookieName     string
	CookieMaxAge   int
}

func Load() Config {
	base := baseDir()

	dbPath := getEnv("DB_PATH", "data/agendamentos.db")
	uploads := getEnv("UPLOADS_DIR", "uploads")

	return Config{
		Port:           getEnv("PORT", "8080"),
		TLSPort:        getEnv("TLS_PORT", "8443"),
		PublicHTTPSURL: publicHTTPSURL(getEnv("PUBLIC_HTTPS_URL", "")),
		ForceHTTPSForm: getBool("FORCE_HTTPS_FORM", true),
		DBPath:         absFrom(base, dbPath),
		UploadsDir:     absFrom(base, uploads),
		TemplatesDir:   filepath.Join(base, "web", "templates"),
		StaticDir:      filepath.Join(base, "web", "static"),
		CertsDir:       absFrom(base, getEnv("CERTS_DIR", "data/certs")),
		BaseDir:        base,
		CookieName:     "agendamento_token",
		CookieMaxAge:   86400 * 7,
	}
}

// publicHTTPSURL normaliza o endereço divulgado no botão e no QR para uma base
// https sem barra nem path final: "192.168.4.1" e "http://192.168.4.1/formulario"
// viram "https://192.168.4.1".
func publicHTTPSURL(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	switch {
	case strings.HasPrefix(v, "https://"):
	case strings.HasPrefix(v, "http://"):
		v = "https://" + strings.TrimPrefix(v, "http://")
	default:
		v = "https://" + v
	}
	v = strings.TrimRight(v, "/")
	v = strings.TrimSuffix(v, "/formulario")
	return strings.TrimRight(v, "/")
}

// baseDir: pasta do binário (systemd/TV Box) ou cwd em `go run`.
func baseDir() string {
	if v := os.Getenv("APP_DIR"); v != "" {
		return v
	}
	exe, err := os.Executable()
	if err != nil {
		cwd, _ := os.Getwd()
		return cwd
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		cwd, _ := os.Getwd()
		return cwd
	}
	dir := filepath.Dir(exe)
	if isTempDir(dir) {
		cwd, _ := os.Getwd()
		return cwd
	}
	return dir
}

func isTempDir(dir string) bool {
	tmp := os.TempDir()
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	tmpAbs, err := filepath.Abs(tmp)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(tmpAbs, abs)
	if err != nil {
		return false
	}
	return rel != ".." && !filepath.IsAbs(rel) && rel != "."
}

func absFrom(base, p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(base, p)
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getBool(key string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "sim", "yes", "on":
		return true
	case "0", "false", "nao", "não", "no", "off":
		return false
	default:
		return fallback
	}
}
