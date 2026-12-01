package handlers

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agendamento/internal/config"
	"agendamento/internal/db"

	"golang.org/x/crypto/bcrypt"
)

const senhaTeste = "segredo123"

func novoServidorTeste(t *testing.T, comSenha bool) *Server {
	t.Helper()
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "teste.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	if comSenha {
		hash, err := bcrypt.GenerateFromPassword([]byte(senhaTeste), bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		if err := database.SalvarSenhaAdm(string(hash)); err != nil {
			t.Fatal(err)
		}
	}

	uploads := filepath.Join(dir, "uploads")
	if err := os.MkdirAll(uploads, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Port:         "8080",
		TLSPort:      "8443",
		UploadsDir:   uploads,
		TemplatesDir: filepath.Join("..", "..", "web", "templates"),
		StaticDir:    filepath.Join("..", "..", "web", "static"),
		CookieName:   "agendamento_token",
		CookieMaxAge: 3600,
	}
	srv, err := New(cfg, database)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return srv
}

func requisitar(t *testing.T, srv *Server, metodo, alvo string, form url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(metodo, alvo, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func cookieAdm(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == "adm_auth" {
			return c
		}
	}
	t.Fatalf("resposta sem cookie adm_auth (status %d)", rec.Code)
	return nil
}

func login(t *testing.T, srv *Server) *http.Cookie {
	t.Helper()
	rec := requisitar(t, srv, http.MethodPost, "/adm", url.Values{"senha": {senhaTeste}}, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("login: status %d, esperado 303", rec.Code)
	}
	return cookieAdm(t, rec)
}

func ehPainelAdm(rec *httptest.ResponseRecorder) bool {
	return strings.Contains(rec.Body.String(), "Lista do dia")
}

func TestCookieForjadoNaoDaAcessoAoAdm(t *testing.T) {
	srv := novoServidorTeste(t, true)
	forjado := &http.Cookie{Name: "adm_auth", Value: "ok"}

	rec := requisitar(t, srv, http.MethodGet, "/adm", nil, forjado)
	if ehPainelAdm(rec) {
		t.Fatal("adm_auth=ok forjado abriu a lista do dia")
	}
	if !strings.Contains(rec.Body.String(), "Área administrativa") {
		t.Fatal("esperava a tela de login")
	}

	rec = requisitar(t, srv, http.MethodPost, "/adm/medicos",
		url.Values{"acao": {"adicionar"}, "nome": {"Dr. Intruso"}}, forjado)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("/adm/medicos com cookie forjado: status %d, esperado 303", rec.Code)
	}
	medicos, err := srv.db.ListarMedicos()
	if err != nil {
		t.Fatal(err)
	}
	if len(medicos) != 0 {
		t.Fatalf("cookie forjado cadastrou médico: %+v", medicos)
	}
}

func TestSenhaErradaNaoAbreSessao(t *testing.T) {
	srv := novoServidorTeste(t, true)
	rec := requisitar(t, srv, http.MethodPost, "/adm", url.Values{"senha": {"errada"}}, nil)
	if !strings.Contains(rec.Body.String(), "Senha incorreta.") {
		t.Fatal("esperava mensagem de senha incorreta")
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "adm_auth" {
			t.Fatalf("senha errada gravou cookie adm_auth=%q", c.Value)
		}
	}
}

func TestLoginAbreSessaoELogoutEncerra(t *testing.T) {
	srv := novoServidorTeste(t, true)
	c := login(t, srv)
	if c.Value == "ok" || len(c.Value) < 32 {
		t.Fatalf("token de sessão fraco: %q", c.Value)
	}
	if c.MaxAge != 12*3600 || !c.HttpOnly {
		t.Fatalf("atributos do cookie mudaram: MaxAge=%d HttpOnly=%v", c.MaxAge, c.HttpOnly)
	}

	if rec := requisitar(t, srv, http.MethodGet, "/adm", nil, c); !ehPainelAdm(rec) {
		t.Fatal("sessão válida não abriu a lista do dia")
	}

	rec := requisitar(t, srv, http.MethodPost, "/adm/medicos",
		url.Values{"acao": {"adicionar"}, "nome": {"Dra. Ana"}}, c)
	if !strings.Contains(rec.Body.String(), "Médico adicionado.") {
		t.Fatal("sessão válida não conseguiu cadastrar médico")
	}

	if outro := login(t, srv); outro.Value == c.Value {
		t.Fatal("dois logins receberam o mesmo token")
	}

	requisitar(t, srv, http.MethodGet, "/adm/sair", nil, c)
	if rec := requisitar(t, srv, http.MethodGet, "/adm", nil, c); ehPainelAdm(rec) {
		t.Fatal("token continuou válido depois do logout")
	}
}

func TestPrimeiroAcessoAbreSessaoEInvalidaAnteriores(t *testing.T) {
	srv := novoServidorTeste(t, false)
	// Sessão aberta antes da (re)definição da senha, como após o
	// "DELETE FROM auth" do README com o serviço ainda no ar.
	antigo, err := srv.sessoes.criar()
	if err != nil {
		t.Fatal(err)
	}

	form := url.Values{"senha": {senhaTeste}, "confirma": {senhaTeste}}
	rec := requisitar(t, srv, http.MethodPost, "/adm", form, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("setup: status %d, esperado 303", rec.Code)
	}
	c := cookieAdm(t, rec)
	if rec := requisitar(t, srv, http.MethodGet, "/adm", nil, c); !ehPainelAdm(rec) {
		t.Fatal("sessão criada no primeiro acesso não abriu a lista do dia")
	}
	velho := &http.Cookie{Name: "adm_auth", Value: antigo}
	if rec := requisitar(t, srv, http.MethodGet, "/adm", nil, velho); ehPainelAdm(rec) {
		t.Fatal("sessão anterior à nova senha continuou válida")
	}
}

func TestUploadsExigemSessaoESemListagem(t *testing.T) {
	srv := novoServidorTeste(t, true)
	foto := []byte("conteudo-da-selfie")
	if err := os.WriteFile(filepath.Join(srv.cfg.UploadsDir, "foto.jpg"), foto, 0o644); err != nil {
		t.Fatal(err)
	}

	for _, c := range []*http.Cookie{nil, {Name: "adm_auth", Value: "ok"}} {
		for _, alvo := range []string{"/uploads/foto.jpg", "/uploads/"} {
			rec := requisitar(t, srv, http.MethodGet, alvo, nil, c)
			if rec.Code != http.StatusNotFound {
				t.Errorf("GET %s sem sessão (cookie %v): status %d, esperado 404", alvo, c, rec.Code)
			}
			if strings.Contains(rec.Body.String(), "foto.jpg") || strings.Contains(rec.Body.String(), string(foto)) {
				t.Errorf("GET %s sem sessão vazou conteúdo: %q", alvo, rec.Body.String())
			}
		}
	}

	c := login(t, srv)
	rec := requisitar(t, srv, http.MethodGet, "/uploads/foto.jpg", nil, c)
	if rec.Code != http.StatusOK || rec.Body.String() != string(foto) {
		t.Fatalf("GET /uploads/foto.jpg com sessão: status %d corpo %q", rec.Code, rec.Body.String())
	}
	rec = requisitar(t, srv, http.MethodGet, "/uploads/", nil, c)
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "foto.jpg") {
		t.Fatalf("GET /uploads/ listou o diretório: status %d corpo %q", rec.Code, rec.Body.String())
	}
}

func TestSessaoExpira(t *testing.T) {
	agora := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	s := novasSessoes(12 * time.Hour)
	s.agora = func() time.Time { return agora }

	token, err := s.criar()
	if err != nil {
		t.Fatal(err)
	}
	if !s.valida(token) {
		t.Fatal("token recém-criado inválido")
	}
	if s.valida("") || s.valida("ok") {
		t.Fatal("token vazio ou desconhecido aceito")
	}

	agora = agora.Add(12*time.Hour - time.Second)
	if !s.valida(token) {
		t.Fatal("token expirou antes do prazo")
	}
	agora = agora.Add(time.Second)
	if s.valida(token) {
		t.Fatal("token continuou válido após 12h")
	}
}
