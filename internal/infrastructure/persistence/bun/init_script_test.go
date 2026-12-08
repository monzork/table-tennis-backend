package bun

import (
	"database/sql"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/sqlitedialect"
)

// The setup script for new databases is written by hand and had fallen behind
// the models by three tables and twenty columns.
func TestInitScriptHasEveryColumn(t *testing.T) {
	raw, err := os.ReadFile("../../../../cmd/migrations/postgresql_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	script := regexp.MustCompile(`--[^\n]*`).ReplaceAllString(string(raw), "")

	columns := map[string]bool{} // "table.column"
	for _, create := range regexp.MustCompile(`(?s)CREATE TABLE IF NOT EXISTS (\w+) \((.*?)\n\);`).FindAllStringSubmatch(script, -1) {
		for _, line := range strings.Split(create[2], "\n") {
			if f := strings.Fields(line); len(f) > 1 {
				columns[create[1]+"."+f[0]] = true
			}
		}
	}
	for _, add := range regexp.MustCompile(`ALTER TABLE (\w+) ADD COLUMN IF NOT EXISTS (\w+)`).FindAllStringSubmatch(script, -1) {
		columns[add[1]+"."+add[2]] = true
	}

	db := bun.NewDB(&sql.DB{}, sqlitedialect.New()) // only reads the model tags
	db.RegisterModel((*EventParticipantModel)(nil), (*GroupParticipantModel)(nil), (*TeamModel)(nil), (*TeamPlayerModel)(nil))
	for _, model := range []any{AccountModel{}, AdminModel{}, DivisionHoldSettingsModel{}, DivisionModel{}, EventModel{}, EventOfficialModel{},
		EventParticipantModel{}, GroupModel{}, GroupParticipantModel{}, MatchModel{}, MatchSetModel{}, PlayerModel{}, PushSubscriptionModel{},
		RuleModel{}, StageRuleModel{}, TeamModel{}, TeamPlayerModel{}, TournamentModel{}} {
		table := db.Table(reflect.TypeOf(model))
		for _, field := range table.Fields {
			if !columns[table.Name+"."+field.Name] {
				t.Errorf("postgresql_init.sql is missing %s.%s", table.Name, field.Name)
			}
		}
	}
}
