package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Agendamento struct {
	ID        int64
	Nome      string
	Telefone  string
	CEP       string
	Medico    string
	FotoPath  string
	DeviceID  string
	CreatedAt time.Time
}

type Medico struct {
	ID     int64  `json:"id"`
	Nome   string `json:"nome"`
	Ativo  bool   `json:"ativo"`
}

type MonitorItem struct {
	NomeMascarado string `json:"nome"`
	Medico        string `json:"medico"`
	Horario       string `json:"horario"`
}

type MonitorResponse struct {
	Total int           `json:"total"`
	Lista []MonitorItem `json:"lista"`
}

type DB struct {
	conn *sql.DB
}

func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("criar pasta do banco: %w", err)
	}

	conn, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if _, err := conn.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		_ = conn.Close()
		return nil, err
	}

	d := &DB{conn: conn}
	if err := d.migrate(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return d, nil
}

func (d *DB) Close() error {
	return d.conn.Close()
}

func (d *DB) migrate() error {
	_, err := d.conn.Exec(`
		CREATE TABLE IF NOT EXISTS agendamentos (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			nome TEXT NOT NULL,
			telefone TEXT NOT NULL,
			cep TEXT NOT NULL,
			medico TEXT NOT NULL DEFAULT '',
			foto_path TEXT NOT NULL,
			device_id TEXT NOT NULL,
			dia TEXT NOT NULL,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		CREATE UNIQUE INDEX IF NOT EXISTS idx_telefone_dia ON agendamentos (telefone, dia);
		CREATE UNIQUE INDEX IF NOT EXISTS idx_device_dia ON agendamentos (device_id, dia);

		CREATE TABLE IF NOT EXISTS medicos (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			nome TEXT NOT NULL UNIQUE,
			ativo INTEGER NOT NULL DEFAULT 1,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);

		CREATE TABLE IF NOT EXISTS auth (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			password_hash TEXT NOT NULL,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
	`)
	if err != nil {
		return err
	}
	// bancos antigos sem coluna medico
	_, _ = d.conn.Exec(`ALTER TABLE agendamentos ADD COLUMN medico TEXT NOT NULL DEFAULT ''`)
	return nil
}

// TemSenhaAdm indica se a senha administrativa já foi cadastrada.
func (d *DB) TemSenhaAdm() (bool, error) {
	var n int
	err := d.conn.QueryRow(`SELECT COUNT(*) FROM auth WHERE id = 1`).Scan(&n)
	return n > 0, err
}

// SalvarSenhaAdm grava o hash bcrypt da senha (única linha id=1).
func (d *DB) SalvarSenhaAdm(passwordHash string) error {
	passwordHash = strings.TrimSpace(passwordHash)
	if passwordHash == "" {
		return fmt.Errorf("hash vazio")
	}
	_, err := d.conn.Exec(`
		INSERT INTO auth (id, password_hash, created_at, updated_at)
		VALUES (1, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		ON CONFLICT(id) DO UPDATE SET
			password_hash = excluded.password_hash,
			updated_at = CURRENT_TIMESTAMP
	`, passwordHash)
	return err
}

// HashSenhaAdm retorna o hash armazenado, ou string vazia se ainda não houver senha.
func (d *DB) HashSenhaAdm() (string, error) {
	var hash string
	err := d.conn.QueryRow(`SELECT password_hash FROM auth WHERE id = 1`).Scan(&hash)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return hash, err
}

func hojeLocal() string {
	return time.Now().Format("2006-01-02")
}

func (d *DB) Inserir(nome, telefone, cep, medico, fotoPath, deviceID string) (*Agendamento, error) {
	telefone = normalizarTelefone(telefone)
	cep = normalizarCEP(cep)
	medico = strings.TrimSpace(medico)
	agora := time.Now()

	res, err := d.conn.Exec(`
		INSERT INTO agendamentos (nome, telefone, cep, medico, foto_path, device_id, dia, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, strings.TrimSpace(nome), telefone, cep, medico, fotoPath, deviceID, hojeLocal(), agora.Format(time.RFC3339))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, ErrDuplicado
		}
		return nil, err
	}

	id, _ := res.LastInsertId()
	return &Agendamento{
		ID:        id,
		Nome:      nome,
		Telefone:  telefone,
		CEP:       cep,
		Medico:    medico,
		FotoPath:  fotoPath,
		DeviceID:  deviceID,
		CreatedAt: agora,
	}, nil
}

var ErrDuplicado = fmt.Errorf("registro duplicado")

func (d *DB) ExistePorDeviceHoje(deviceID string) (bool, error) {
	var n int
	err := d.conn.QueryRow(`
		SELECT COUNT(*) FROM agendamentos
		WHERE device_id = ? AND dia = ?
	`, deviceID, hojeLocal()).Scan(&n)
	return n > 0, err
}

func (d *DB) ExistePorTelefoneHoje(telefone string) (bool, error) {
	var n int
	err := d.conn.QueryRow(`
		SELECT COUNT(*) FROM agendamentos
		WHERE telefone = ? AND dia = ?
	`, normalizarTelefone(telefone), hojeLocal()).Scan(&n)
	return n > 0, err
}

func (d *DB) ListarHoje() ([]Agendamento, error) {
	rows, err := d.conn.Query(`
		SELECT id, nome, telefone, cep, COALESCE(medico,''), foto_path, device_id, created_at
		FROM agendamentos
		WHERE dia = ?
		ORDER BY created_at ASC
	`, hojeLocal())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Agendamento
	for rows.Next() {
		var a Agendamento
		var created string
		if err := rows.Scan(&a.ID, &a.Nome, &a.Telefone, &a.CEP, &a.Medico, &a.FotoPath, &a.DeviceID, &created); err != nil {
			return nil, err
		}
		a.CreatedAt = parseTime(created)
		list = append(list, a)
	}
	return list, rows.Err()
}

func (d *DB) MonitorHoje() (MonitorResponse, error) {
	list, err := d.ListarHoje()
	if err != nil {
		return MonitorResponse{}, err
	}
	out := MonitorResponse{
		Total: len(list),
		Lista: make([]MonitorItem, 0, len(list)),
	}
	for _, a := range list {
		out.Lista = append(out.Lista, MonitorItem{
			NomeMascarado: MascararNome(a.Nome),
			Medico:        a.Medico,
			Horario:       a.CreatedAt.Format("15:04"),
		})
	}
	return out, nil
}

func (d *DB) ListarMedicosAtivos() ([]Medico, error) {
	rows, err := d.conn.Query(`
		SELECT id, nome, ativo FROM medicos
		WHERE ativo = 1
		ORDER BY nome COLLATE NOCASE ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMedicos(rows)
}

func (d *DB) ListarMedicos() ([]Medico, error) {
	rows, err := d.conn.Query(`
		SELECT id, nome, ativo FROM medicos
		ORDER BY ativo DESC, nome COLLATE NOCASE ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMedicos(rows)
}

func scanMedicos(rows *sql.Rows) ([]Medico, error) {
	var list []Medico
	for rows.Next() {
		var m Medico
		var ativo int
		if err := rows.Scan(&m.ID, &m.Nome, &ativo); err != nil {
			return nil, err
		}
		m.Ativo = ativo == 1
		list = append(list, m)
	}
	return list, rows.Err()
}

func (d *DB) AdicionarMedico(nome string) error {
	nome = strings.TrimSpace(nome)
	if nome == "" {
		return fmt.Errorf("nome vazio")
	}
	_, err := d.conn.Exec(`INSERT INTO medicos (nome, ativo) VALUES (?, 1)`, nome)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		_, err = d.conn.Exec(`UPDATE medicos SET ativo = 1 WHERE nome = ? COLLATE NOCASE`, nome)
	}
	return err
}

func (d *DB) DesativarMedico(id int64) error {
	_, err := d.conn.Exec(`UPDATE medicos SET ativo = 0 WHERE id = ?`, id)
	return err
}

func (d *DB) AtivarMedico(id int64) error {
	_, err := d.conn.Exec(`UPDATE medicos SET ativo = 1 WHERE id = ?`, id)
	return err
}

func (d *DB) MedicoAtivoExiste(nome string) (bool, error) {
	var n int
	err := d.conn.QueryRow(`
		SELECT COUNT(*) FROM medicos
		WHERE ativo = 1 AND nome = ? COLLATE NOCASE
	`, strings.TrimSpace(nome)).Scan(&n)
	return n > 0, err
}

func MascararNome(nome string) string {
	parts := strings.Fields(strings.TrimSpace(nome))
	if len(parts) == 0 {
		return "***"
	}
	mask := func(s string) string {
		r := []rune(s)
		if len(r) <= 1 {
			return string(r) + "*"
		}
		if len(r) == 2 {
			return string(r[0]) + "*"
		}
		return string(r[0]) + strings.Repeat("*", len(r)-1)
	}
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = mask(p)
	}
	return strings.Join(out, " ")
}

func normalizarTelefone(t string) string {
	var b strings.Builder
	for _, r := range t {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func normalizarCEP(c string) string {
	var b strings.Builder
	for _, r := range c {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	s := b.String()
	if len(s) == 8 {
		return s[:5] + "-" + s[5:]
	}
	return s
}

func parseTime(s string) time.Time {
	formats := []string{
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05Z",
		"2006-01-02T15:04:05",
	}
	for _, f := range formats {
		if t, err := time.ParseInLocation(f, s, time.Local); err == nil {
			return t
		}
	}
	return time.Now()
}
