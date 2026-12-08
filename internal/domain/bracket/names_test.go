package bracket

import "testing"

func TestDisplayName(t *testing.T) {
	for in, want := range map[string]string{
		"Round of 16":                      "Octavos de Final",
		"groups_elimination":               "Grupos + Eliminación",
		"Dec 08, 2026":                     "Dic 08, 2026",
		"r16":                              "Octavos de Final",
		"Segunda - Group B":                "Segunda - Grupo B",
		"Copa - Women's Singles (Primera)": "Copa - Individual Femenino (Primera)",
		"Losers Round 2":                   "Ronda 2 de Perdedores",
		"Torneo Orlando José":              "Torneo Orlando José",
		"Quarter-Finals":                   "Cuartos de Final",
	} {
		if got := DisplayName("es", in); got != want {
			t.Errorf("DisplayName(es, %q) = %q, want %q", in, got, want)
		}
	}
	if got := DisplayName("en", "Round of 16"); got != "Round of 16" {
		t.Errorf("English must be left alone, got %q", got)
	}
}
