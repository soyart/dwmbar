package main

import (
	"encoding/json"
	"fmt"
	"os"

	"dwmbar/config"
)

func main() {
	j, err := json.MarshalIndent(config.NewFromJSON(nil), "", "\t")
	if err != nil {
		panic(err)
	}
	fmt.Fprintf(os.Stdout, "%s\n", j)
}
