package handler

import (
	"fmt"
	"strconv"
	"strings"
	"table-tennis-backend/internal/interfaces/http/web"

	"table-tennis-backend/internal/application/tournament"
	eventdomain "table-tennis-backend/internal/domain/event"
)

// createCommand reads the create-tournament form.
func createCommand(c *web.Ctx) tournament.CreateTournamentCommand {
	skipElo := c.FormValue("skipElo") == "on" || c.FormValue("skipElo") == "true"
	divisionIDs := formValues(c, "divisionIds[]")
	if id := c.FormValue("divisionId"); len(divisionIDs) == 0 && id != "" {
		divisionIDs = []string{id}
	}
	if skipElo {
		divisionIDs = []string{"none"}
	}

	categories := map[tournament.Category]tournament.CategoryConfig{}
	for _, category := range tournament.Categories {
		categories[category] = categoryConfig(c, string(category))
	}

	var customSinglesEvents []tournament.CustomEventConfig
	for i := 0; i < 20; i++ {
		suffix := strconv.Itoa(i)
		customName := c.FormValue("customEventName_" + suffix)
		if customName == "" {
			continue
		}
		ids := formValues(c, "customEventParticipants_"+suffix+"[]")
		format := c.FormValue("customEventFormat_" + suffix)
		if format == "" {
			format = "groups_elimination"
		}
		passCount := 2
		fmt.Sscanf(c.FormValue("customEventPassCount_"+suffix), "%d", &passCount)
		parseElo := func(field string) int16 {
			v, err := strconv.ParseInt(strings.TrimSpace(c.FormValue(field+suffix)), 10, 16)
			if err != nil || v < 0 {
				return 0
			}
			return int16(v)
		}
		minElo, maxElo := parseElo("customEventMinElo_"), parseElo("customEventMaxElo_")
		pool := []string{}
		for _, rawId := range c.Request().PostArgs().PeekMulti("customEventPool[]") {
			pool = append(pool, string(rawId))
		}
		customSinglesEvents = append(customSinglesEvents, tournament.CustomEventConfig{
			Range:          eventdomain.EloRange{Min: minElo, Max: maxElo, Gender: c.FormValue("customEventGender_" + suffix)},
			Name:           customName,
			Format:         format,
			GroupPassCount: passCount,
			PlayerIDs:      ids,
			SharedPool:     pool,
		})
	}

	return tournament.CreateTournamentCommand{
		Name:             c.FormValue("name"),
		DivisionIDs:      divisionIDs,
		SkipElo:          skipElo,
		StartDate:        c.FormValue("startDate"),
		EndDate:          c.FormValue("endDate"),
		Categories:       categories,
		YouthCategories:  formValues(c, "youthCategories[]"),
		CustomEvents:     customSinglesEvents,
		ExistingEventIDs: formValues(c, "existingTournamentIds[]"),
	}
}

func categoryConfig(c *web.Ctx, key string) tournament.CategoryConfig {
	format := c.FormValue("format" + key)
	if format == "" {
		format = c.FormValue("format")
	}
	passCount := 2
	_, _ = fmt.Sscanf(c.FormValue("groupPassCount"+key), "%d", &passCount)
	// An empty category pool falls back to the shared one.
	ids := formValues(c, "participantIds"+key+"[]")
	if len(ids) == 0 {
		ids = formValues(c, "participant_ids[]")
	}
	return tournament.CategoryConfig{
		Auto:           c.FormValue("auto"+key) == "on",
		Format:         format,
		GroupPassCount: passCount,
		PlayerIDs:      ids,
		AgeCategories:  formValues(c, "ageCategories"+key+"[]"),
	}
}
