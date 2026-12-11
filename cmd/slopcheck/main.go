package main

import (
	"fmt"
	"os"
	"runtime/debug"

	"golang.org/x/tools/go/analysis/multichecker"

	"github.com/jaguellz/slopcheck/analyzers"
	"github.com/jaguellz/slopcheck/protoreserved"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "proto-reserved":
			os.Exit(protoreserved.Run(os.Args[2:], os.Stdout, os.Stderr))
		case "version":
			if len(os.Args) == 2 {
				printVersion()
				return
			}
		}
	}
	multichecker.Main(analyzers.All()...)
}

func printVersion() {
	info, ok := debug.ReadBuildInfo()
	version := "(devel)"
	if ok && info.Main.Version != "" {
		version = info.Main.Version
	}
	fmt.Printf("slopcheck %s\n", version)
	if !ok {
		return
	}
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision", "vcs.modified":
			fmt.Printf("%s=%s\n", setting.Key, setting.Value)
		}
	}
}
