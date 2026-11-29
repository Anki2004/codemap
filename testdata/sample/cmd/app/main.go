package main

import (
	"fmt"

	"github.com/google/uuid"

	"example.com/sample/internal/store"
	"example.com/sample/internal/util"
)

func main() {
	fmt.Println(uuid.New(), store.Open(), util.Slug("x"))
}
