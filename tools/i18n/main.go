package main

import (
	"encoding/json"
	"fmt"
	"os"

	"godownloader/i18nkeys"
)

func main() {
	keys, err := i18nkeys.Extract(os.DirFS("app/frontend"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	out := map[string]string{"_name": "English"}
	for _, k := range keys {
		out[k] = k
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	if err := os.WriteFile("app/frontend/locales/en.json", append(b, '\n'), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("%d strings written to app/frontend/locales/en.json\n", len(keys))
}
