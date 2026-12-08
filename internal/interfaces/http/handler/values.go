package handler

import "github.com/gofiber/fiber/v2"

// formValues and queryValues return every value sent under a repeated name.
func formValues(c *fiber.Ctx, key string) []string {
	return texts(c.Request().PostArgs().PeekMulti(key))
}

func queryValues(c *fiber.Ctx, key string) []string {
	return texts(c.Request().URI().QueryArgs().PeekMulti(key))
}

func texts(raw [][]byte) []string {
	var out []string
	for _, v := range raw {
		out = append(out, string(v))
	}
	return out
}
