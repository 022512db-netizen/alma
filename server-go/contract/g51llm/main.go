// Command g51llm is contract.sh's mock LLM for CT_G51_RECOVERY: a mockllm
// server on a fixed address (os.Args[1]), so a provider seeded before the
// server boots reaches it. Every turn answers "ct-g51 resumed"; it runs
// until killed.
package main

import (
	"fmt"
	"os"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: g51llm <host:port>")
		os.Exit(2)
	}
	s, err := mockllm.NewAt(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "g51llm:", err)
		os.Exit(1)
	}
	s.SetModels("mock-custom")
	s.SetDefault(mockllm.Reply{Text: "ct-g51 resumed"})
	fmt.Println("g51llm on", s.URL)
	select {}
}
