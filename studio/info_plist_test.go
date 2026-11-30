package main

import (
	"encoding/xml"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
)

// macOS 15 and later asks before an app browses the local network (Apple TN3179). Studio browses Bonjour for phones, so both Info.plist
// templates the Wails build uses must say why (NSLocalNetworkUsageDescription) and name the service (NSBonjourServices). The service name
// in the plist must be the one the browse uses, or the browse is not what the plist declared.
func TestInfoPlistsDeclareTheLocalNetworkAccess(t *testing.T) {
	for _, name := range []string{"build/darwin/Info.plist", "build/darwin/Info.dev.plist"} {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			text := string(raw)

			// The templates hold {{...}} text between elements; the XML around it must still be well formed.
			dec := xml.NewDecoder(strings.NewReader(text))
			dec.Strict = false
			for {
				if _, err := dec.Token(); err == io.EOF {
					break
				} else if err != nil {
					t.Fatalf("not well-formed XML: %v", err)
				}
			}

			if n := strings.Count(text, "<key>NSLocalNetworkUsageDescription</key>"); n != 1 {
				t.Fatalf("NSLocalNetworkUsageDescription appears %d times, want 1", n)
			}
			reason := regexp.MustCompile(`<key>NSLocalNetworkUsageDescription</key>\s*<string>([^<]+)</string>`).FindStringSubmatch(text)
			if reason == nil || len(strings.TrimSpace(reason[1])) < 20 {
				t.Fatalf("NSLocalNetworkUsageDescription has no real sentence: %v", reason)
			}

			if n := strings.Count(text, "<key>NSBonjourServices</key>"); n != 1 {
				t.Fatalf("NSBonjourServices appears %d times, want 1", n)
			}
			list := regexp.MustCompile(`<key>NSBonjourServices</key>\s*<array>((?:\s*<string>[^<]*</string>)*)\s*</array>`).FindStringSubmatch(text)
			if list == nil {
				t.Fatal("NSBonjourServices is not an array of strings")
			}
			if !strings.Contains(list[1], "<string>"+mdnsServiceType+"</string>") {
				t.Fatalf("NSBonjourServices %q does not name %q, the service Studio browses", list[1], mdnsServiceType)
			}
		})
	}
}
