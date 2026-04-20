package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "uprox requires -config flag. See config.yaml for an example.")
	os.Exit(1)
}