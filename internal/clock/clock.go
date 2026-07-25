// Package clock ajusta o relógio do sistema a partir de uma fonte externa
// confiável (a hora do celular do usuário), útil em TV Box sem RTC com bateria
// e sem acesso à internet para NTP.
package clock

import "time"

// MinValid e MaxValid delimitam a janela plausível de datas aceitas. Protege
// contra clientes enviando timestamps absurdos (1970, ano 9999, etc.).
var (
	MinValid = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	MaxValid = time.Date(2035, 1, 1, 0, 0, 0, 0, time.UTC)
)

// Plausivel indica se t está dentro da janela aceitável.
func Plausivel(t time.Time) bool {
	return t.After(MinValid) && t.Before(MaxValid)
}
