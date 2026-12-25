// Command apikey makes a key for the API:
//
//	go run ./cmd/apikey -name anna -schema public
//	go run ./cmd/apikey -name portal -schema public -access visits
//
// The key is shown once and stored nowhere. Add the printed entry to API_KEYS
// and restart the API; remove the entry to take the access away.
package main

import (
	"flag"
	"fmt"
	"log"

	"recurringjob/internal/common/auth"
)

func main() {
	name := flag.String("name", "", "the person or program the key is for")
	schema := flag.String("schema", "", "tenant schema the key opens")
	access := flag.String("access", auth.AccessFull, "full, or visits for GET /visits only")
	flag.Parse()

	key, entry, err := auth.NewKey(*name, *schema, *access)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Key, shown only now (send it as \"Authorization: Bearer <key>\"):\n%s\n\nAdd to API_KEYS, separated by commas:\n%s\n", key, entry)
}
