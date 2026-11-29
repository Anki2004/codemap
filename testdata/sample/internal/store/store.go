package store

import (
	"os"

	"example.com/sample/internal/util"
)

func Open() string {
	return util.Slug(os.Getenv("DB"))
}
