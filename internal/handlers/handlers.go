package handlers

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"agendamento/internal/clock"
	"agendamento/internal/config"
	"agendamento/internal/db"

	"github.com/google/uuid"
	"github.com/skip2/go-qrcode"
	"golang.org/x/crypto/bcrypt"
)

// admSessaoDuracao é o tempo de vida da sessão administrativa (cookie adm_auth).
const admSessaoDuracao = 12 * time.Hour

type Server struct {
	cfg     config.Config
	db      *db.DB
	tmpl    *template.Template
	mux     *http.ServeMux
	sessoes *sessoes
}

func New(cfg config.Config, database *db.DB) (*Server, error) {
	tmpl, err := template.ParseGlob(filepath.Join(cfg.TemplatesDir, "*.html"))
	if err != nil {
		return nil, fmt.Errorf("templates (%s): %w", cfg.TemplatesDir, err)
	}
	s := &Server{
		cfg:     cfg,
		db:      database,
		tmpl:    tmpl,
		mux:     http.NewServeMux(),
		sessoes: novasSessoes(admSessaoDuracao),
	}
	s.routes()
	return s, nil
}

func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) routes() {
	s.mux.HandleFunc("/", s.handleHome)
	s.mux.HandleFunc("/qrcode", s.handleQRPage)
	s.mux.HandleFunc("/qrcode.png", s.handleQRImage)
	s.mux.HandleFunc("/formulario", s.handleFormulario)
	s.mux.HandleFunc("/registrar", s.handleRegistrar)
	s.mux.HandleFunc("/api/monitor", s.handleMonitor)
	s.mux.HandleFunc("/api/hora", s.handleHora)
	s.mux.HandleFunc("/adm", s.handleAdm)
	s.mux.HandleFunc("/adm/medicos", s.handleAdmMedicos)
	s.mux.HandleFunc("/adm/sair", s.handleAdmLogout)
	s.mux.Handle("/uploads/", s.somenteAdm(semListagem(http.StripPrefix("/uploads/", http.FileServer(http.Dir(s.cfg.UploadsDir))))))
	s.mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir(s.cfg.StaticDir))))
}

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	_ = s.tmpl.ExecuteTemplate(w, "home.html", map[string]any{
		"FormURL": s.formURL(r),
		"Hoje":    time.Now().Format("02/01/2006"),
	})
}

func (s *Server) handleQRPage(w http.ResponseWriter, r *http.Request) {
	_ = s.tmpl.ExecuteTemplate(w, "qrcode.html", map[string]any{
		"FormURL": s.formURL(r),
	})
}

func (s *Server) handleFormulario(w http.ResponseWriter, r *http.Request) {
	if destino := s.redirectHTTPS(r); destino != "" {
		http.Redirect(w, r, destino, http.StatusFound)
		return
	}

	deviceID := s.deviceID(r)
	if deviceID != "" {
		exists, err := s.db.ExistePorDeviceHoje(deviceID)
		if err == nil && exists {
			_ = s.tmpl.ExecuteTemplate(w, "ja_registrado.html", nil)
			return
		}
	}
	s.renderForm(w, nil)
}

func (s *Server) renderForm(w http.ResponseWriter, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	medicos, err := s.db.ListarMedicosAtivos()
	if err != nil {
		http.Error(w, "Erro ao carregar médicos", http.StatusInternalServerError)
		return
	}
	data["Medicos"] = medicos
	_ = s.tmpl.ExecuteTemplate(w, "formulario.html", data)
}

func (s *Server) handleRegistrar(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Redirect(w, r, "/formulario", http.StatusSeeOther)
		return
	}

	deviceID := s.deviceID(r)
	if deviceID == "" {
		deviceID = uuid.NewString()
	}

	exists, err := s.db.ExistePorDeviceHoje(deviceID)
	if err != nil {
		http.Error(w, "Erro interno", http.StatusInternalServerError)
		return
	}
	if exists {
		s.setDeviceCookie(w, deviceID)
		_ = s.tmpl.ExecuteTemplate(w, "ja_registrado.html", nil)
		return
	}

	if err := r.ParseMultipartForm(10 << 20); err != nil {
		http.Error(w, "Formulário inválido", http.StatusBadRequest)
		return
	}

	nome := strings.TrimSpace(r.FormValue("nome"))
	telefone := strings.TrimSpace(r.FormValue("telefone"))
	cep := strings.TrimSpace(r.FormValue("cep"))
	medico := strings.TrimSpace(r.FormValue("medico"))

	base := map[string]any{
		"Nome":     nome,
		"Telefone": telefone,
		"CEP":      cep,
		"Medico":   medico,
	}

	if nome == "" || telefone == "" || cep == "" || medico == "" {
		base["Erro"] = "Preencha nome, telefone, CEP e médico."
		s.renderForm(w, base)
		return
	}

	okMed, err := s.db.MedicoAtivoExiste(medico)
	if err != nil || !okMed {
		base["Erro"] = "Selecione um médico válido da lista."
		s.renderForm(w, base)
		return
	}

	digitsPhone := onlyDigits(telefone)
	if len(digitsPhone) < 10 || len(digitsPhone) > 11 {
		base["Erro"] = "Telefone inválido. Use DDD + número."
		s.renderForm(w, base)
		return
	}

	digitsCEP := onlyDigits(cep)
	if len(digitsCEP) != 8 {
		base["Erro"] = "CEP inválido. Informe 8 dígitos."
		s.renderForm(w, base)
		return
	}

	file, header, err := r.FormFile("foto")
	if err != nil {
		base["Erro"] = "Tire a selfie antes de enviar."
		s.renderForm(w, base)
		return
	}
	defer file.Close()

	ct := header.Header.Get("Content-Type")
	ext := extensaoFoto(ct, header.Filename)
	if ext == "" {
		base["Erro"] = "Formato de foto não suportado. Use JPG ou PNG."
		s.renderForm(w, base)
		return
	}

	if err := os.MkdirAll(s.cfg.UploadsDir, 0o755); err != nil {
		http.Error(w, "Erro ao salvar foto", http.StatusInternalServerError)
		return
	}

	filename := fmt.Sprintf("%s%s", uuid.NewString(), ext)
	destPath := filepath.Join(s.cfg.UploadsDir, filename)
	dst, err := os.Create(destPath)
	if err != nil {
		http.Error(w, "Erro ao salvar foto", http.StatusInternalServerError)
		return
	}
	if _, err := io.Copy(dst, file); err != nil {
		dst.Close()
		_ = os.Remove(destPath)
		http.Error(w, "Erro ao salvar foto", http.StatusInternalServerError)
		return
	}
	dst.Close()

	_, err = s.db.Inserir(nome, telefone, cep, medico, filename, deviceID)
	if err != nil {
		_ = os.Remove(destPath)
		if err == db.ErrDuplicado {
			s.setDeviceCookie(w, deviceID)
			_ = s.tmpl.ExecuteTemplate(w, "ja_registrado.html", map[string]any{
				"Mensagem": "Este telefone ou aparelho já possui registro hoje.",
			})
			return
		}
		http.Error(w, "Erro ao registrar", http.StatusInternalServerError)
		return
	}

	s.setDeviceCookie(w, deviceID)
	_ = s.tmpl.ExecuteTemplate(w, "sucesso.html", map[string]any{
		"Nome": nome,
	})
}

func (s *Server) handleMonitor(w http.ResponseWriter, r *http.Request) {
	data, err := s.db.MonitorHoje()
	if err != nil {
		http.Error(w, "erro", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(data)
}

// syncToleranceForward é o quanto o relógio pode estar atrasado em relação ao
// celular antes de aceitarmos o ajuste. Evita reescrever o relógio a cada
// requisição por diferenças pequenas de fuso/latência.
const syncToleranceForward = 90 * time.Second

// handleHora recebe a hora do celular e corrige o relógio do sistema quando ele
// está claramente atrasado (TV Box sem RTC, sem internet). Correção é
// forward-only e restrita a uma janela plausível de datas: um cliente não
// consegue atrasar o relógio nem cravar uma data absurda.
func (s *Server) handleHora(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")

	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = json.NewEncoder(w).Encode(map[string]any{"applied": false, "erro": "use POST"})
		return
	}

	var body struct {
		EpochMs int64 `json:"epochMs"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&body); err != nil || body.EpochMs <= 0 {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"applied": false, "erro": "epochMs inválido"})
		return
	}

	proposto := time.UnixMilli(body.EpochMs)
	agora := time.Now()

	resp := map[string]any{
		"applied":     false,
		"serverEpoch": agora.UnixMilli(),
	}

	if !clock.Plausivel(proposto) {
		resp["erro"] = "fora da janela plausível"
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(resp)
		return
	}

	// Só ajusta se o relógio local está implausível (ex.: pós-boot, ano 1970)
	// ou atrasado além da tolerância. Nunca recua um relógio já plausível.
	precisaAjuste := !clock.Plausivel(agora) || proposto.Sub(agora) > syncToleranceForward
	if !precisaAjuste {
		_ = json.NewEncoder(w).Encode(resp)
		return
	}

	if err := clock.Set(proposto); err != nil {
		log.Printf("hora: falha ao ajustar relógio: %v", err)
		resp["erro"] = "sem permissão para ajustar"
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(resp)
		return
	}

	log.Printf("hora: relógio ajustado de %s para %s (fonte: celular)",
		agora.Format(time.RFC3339), proposto.Format(time.RFC3339))
	resp["applied"] = true
	resp["serverEpoch"] = time.Now().UnixMilli()
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleQRImage(w http.ResponseWriter, r *http.Request) {
	url := s.formURL(r)
	png, err := qrcode.Encode(url, qrcode.Medium, 512)
	if err != nil {
		http.Error(w, "erro qr", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(png)
}

func (s *Server) handleAdm(w http.ResponseWriter, r *http.Request) {
	temSenha, err := s.db.TemSenhaAdm()
	if err != nil {
		http.Error(w, "Erro interno", http.StatusInternalServerError)
		return
	}

	// Primeiro acesso: cadastra a senha hasheada na tabela auth.
	if !temSenha {
		if r.Method == http.MethodPost {
			senha := r.FormValue("senha")
			confirma := r.FormValue("confirma")
			if len(senha) < 6 {
				_ = s.tmpl.ExecuteTemplate(w, "staff_login.html", map[string]any{
					"Setup": true,
					"Erro":  "A senha deve ter pelo menos 6 caracteres.",
				})
				return
			}
			if senha != confirma {
				_ = s.tmpl.ExecuteTemplate(w, "staff_login.html", map[string]any{
					"Setup": true,
					"Erro":  "As senhas não coincidem.",
				})
				return
			}
			hash, err := bcrypt.GenerateFromPassword([]byte(senha), bcrypt.DefaultCost)
			if err != nil {
				http.Error(w, "Erro ao proteger senha", http.StatusInternalServerError)
				return
			}
			if err := s.db.SalvarSenhaAdm(string(hash)); err != nil {
				http.Error(w, "Erro ao salvar senha", http.StatusInternalServerError)
				return
			}
			// Senha nova (primeiro acesso ou após DELETE FROM auth): sessões
			// abertas com a senha anterior deixam de valer.
			s.sessoes.encerrarTodas()
			if err := s.setAdmCookie(w); err != nil {
				http.Error(w, "Erro ao abrir sessão", http.StatusInternalServerError)
				return
			}
			http.Redirect(w, r, "/adm", http.StatusSeeOther)
			return
		}
		_ = s.tmpl.ExecuteTemplate(w, "staff_login.html", map[string]any{
			"Setup": true,
		})
		return
	}

	if r.Method == http.MethodPost && r.FormValue("senha") != "" && !s.isAdm(r) {
		pass := r.FormValue("senha")
		hash, err := s.db.HashSenhaAdm()
		if err != nil || hash == "" {
			http.Error(w, "Erro interno", http.StatusInternalServerError)
			return
		}
		if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(pass)); err != nil {
			_ = s.tmpl.ExecuteTemplate(w, "staff_login.html", map[string]any{
				"Erro": "Senha incorreta.",
			})
			return
		}
		if err := s.setAdmCookie(w); err != nil {
			http.Error(w, "Erro ao abrir sessão", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/adm", http.StatusSeeOther)
		return
	}

	if !s.isAdm(r) {
		_ = s.tmpl.ExecuteTemplate(w, "staff_login.html", nil)
		return
	}

	s.renderAdm(w, "")
}

func (s *Server) handleAdmMedicos(w http.ResponseWriter, r *http.Request) {
	if !s.isAdm(r) {
		http.Redirect(w, r, "/adm", http.StatusSeeOther)
		return
	}
	if r.Method != http.MethodPost {
		http.Redirect(w, r, "/adm", http.StatusSeeOther)
		return
	}
	_ = r.ParseForm()
	acao := r.FormValue("acao")
	msg := ""

	switch acao {
	case "adicionar":
		nome := strings.TrimSpace(r.FormValue("nome"))
		if nome == "" {
			msg = "Informe o nome do médico."
		} else if err := s.db.AdicionarMedico(nome); err != nil {
			msg = "Não foi possível adicionar (nome duplicado?)."
		} else {
			msg = "Médico adicionado."
		}
	case "desativar":
		id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
		_ = s.db.DesativarMedico(id)
		msg = "Médico desativado."
	case "ativar":
		id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
		_ = s.db.AtivarMedico(id)
		msg = "Médico reativado."
	}
	s.renderAdm(w, msg)
}

func (s *Server) renderAdm(w http.ResponseWriter, msg string) {
	lista, err := s.db.ListarHoje()
	if err != nil {
		http.Error(w, "Erro ao listar", http.StatusInternalServerError)
		return
	}
	medicos, err := s.db.ListarMedicos()
	if err != nil {
		http.Error(w, "Erro ao listar médicos", http.StatusInternalServerError)
		return
	}

	type item struct {
		Ordem    int
		Nome     string
		Telefone string
		CEP      string
		Medico   string
		FotoURL  string
		Horario  string
	}
	items := make([]item, 0, len(lista))
	for i, a := range lista {
		items = append(items, item{
			Ordem:    i + 1,
			Nome:     a.Nome,
			Telefone: formatTelefone(a.Telefone),
			CEP:      a.CEP,
			Medico:   a.Medico,
			FotoURL:  "/uploads/" + a.FotoPath,
			Horario:  a.CreatedAt.Format("15:04"),
		})
	}

	_ = s.tmpl.ExecuteTemplate(w, "staff.html", map[string]any{
		"Total":   len(items),
		"Lista":   items,
		"Medicos": medicos,
		"Msg":     msg,
		"Hoje":    time.Now().Format("02/01/2006"),
	})
}

func (s *Server) handleAdmLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("adm_auth"); err == nil {
		s.sessoes.encerrar(c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "adm_auth",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
	})
	http.Redirect(w, r, "/adm", http.StatusSeeOther)
}

func (s *Server) isAdm(r *http.Request) bool {
	c, err := r.Cookie("adm_auth")
	return err == nil && s.sessoes.valida(c.Value)
}

func (s *Server) setAdmCookie(w http.ResponseWriter) error {
	token, err := s.sessoes.criar()
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "adm_auth",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(admSessaoDuracao / time.Second),
	})
	return nil
}

// somenteAdm restringe a rota a quem tem sessão administrativa. As selfies em
// /uploads/ só aparecem na lista do /adm e não podem ficar abertas na rede.
func (s *Server) somenteAdm(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.isAdm(r) {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// semListagem impede que o FileServer liste o conteúdo de diretórios.
func semListagem(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) deviceID(r *http.Request) string {
	c, err := r.Cookie(s.cfg.CookieName)
	if err != nil || c.Value == "" {
		return ""
	}
	return c.Value
}

func (s *Server) setDeviceCookie(w http.ResponseWriter, id string) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cfg.CookieName,
		Value:    id,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   s.cfg.CookieMaxAge,
	})
}

// redirectHTTPS devolve o destino seguro quando o formulário foi aberto sem TLS
// (link antigo, portal cativo na :80 ou acesso direto à :8080). Devolve string
// vazia quando a requisição já é segura ou quando não há destino https válido.
func (s *Server) redirectHTTPS(r *http.Request) string {
	if !s.cfg.ForceHTTPSForm || r.TLS != nil {
		return ""
	}
	destino := s.formURL(r)
	if !strings.HasPrefix(destino, "https://") {
		return ""
	}
	return destino
}

func (s *Server) formURL(r *http.Request) string {
	if s.cfg.PublicHTTPSURL != "" {
		return s.cfg.PublicHTTPSURL + "/formulario"
	}

	ip := localIP()
	host := r.Host
	if s.cfg.TLSPort != "" && s.cfg.TLSPort != "0" {
		if ip != "" {
			host = ip + ":" + s.cfg.TLSPort
		} else if host != "" {
			h, _, err := net.SplitHostPort(host)
			if err != nil {
				h = host
			}
			if h == "localhost" || h == "127.0.0.1" {
				host = "localhost:" + s.cfg.TLSPort
			} else {
				host = h + ":" + s.cfg.TLSPort
			}
		} else {
			host = "localhost:" + s.cfg.TLSPort
		}
		return "https://" + host + "/formulario"
	}

	if host == "" || strings.HasPrefix(host, "localhost") || strings.HasPrefix(host, "127.") {
		if ip != "" {
			host = ip + ":" + s.cfg.Port
		} else {
			host = "localhost:" + s.cfg.Port
		}
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + host + "/formulario"
}

func localIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var fallback string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		name := strings.ToLower(iface.Name)
		if strings.Contains(name, "docker") || strings.Contains(name, "veth") {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4[0] == 169 {
				continue
			}
			if ip4.IsPrivate() {
				return ip4.String()
			}
			if fallback == "" {
				fallback = ip4.String()
			}
		}
	}
	return fallback
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func extensaoFoto(contentType, filename string) string {
	ct := strings.ToLower(contentType)
	switch {
	case strings.Contains(ct, "jpeg"), strings.Contains(ct, "jpg"):
		return ".jpg"
	case strings.Contains(ct, "png"):
		return ".png"
	case strings.Contains(ct, "webp"):
		return ".webp"
	}
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".jpg", ".jpeg":
		return ".jpg"
	case ".png":
		return ".png"
	case ".webp":
		return ".webp"
	}
	return ""
}

func formatTelefone(t string) string {
	d := onlyDigits(t)
	switch len(d) {
	case 11:
		return fmt.Sprintf("(%s) %s-%s", d[:2], d[2:7], d[7:])
	case 10:
		return fmt.Sprintf("(%s) %s-%s", d[:2], d[2:6], d[6:])
	default:
		return t
	}
}
