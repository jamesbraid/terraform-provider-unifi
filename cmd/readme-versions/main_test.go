package main

import (
	"strings"
	"testing"
)

func TestReplaceBlockWritesBetweenTheMarkers(t *testing.T) {
	readme := "# Title\n\n" + beginMarker + "\nstale\n" + endMarker + "\n\nRest.\n"
	got, err := replaceBlock([]byte(readme), "fresh")
	if err != nil {
		t.Fatal(err)
	}
	want := "# Title\n\n" + beginMarker + "\nfresh\n" + endMarker + "\n\nRest.\n"
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	again, err := replaceBlock(got, "fresh")
	if err != nil || string(again) != want {
		t.Errorf("a second run changed the README: %q, %v", again, err)
	}
}

func TestReplaceBlockRefusesMissingOrMisorderedMarkers(t *testing.T) {
	for name, readme := range map[string]string{
		"no markers":   "# Title\n",
		"only begin":   beginMarker + "\n",
		"twice":        beginMarker + endMarker + beginMarker + endMarker,
		"out of order": endMarker + "\n" + beginMarker + "\n",
	} {
		if _, err := replaceBlock([]byte(readme), "x"); err == nil {
			t.Errorf("%s: wrote a block instead of refusing", name)
		}
	}
}

func TestVersionSentencesNameBothReleases(t *testing.T) {
	got := versionSentences("10.6.109", "11.0.104")
	for _, want := range []string{
		"serves UniFi Network 10.6.109 through 11.0.104.",
		"run against UniFi Network 10.6.109 as a standalone controller",
		"run against UniFi Network 11.0.104 on a UniFi OS console",
		"because Network 11 has no standalone build.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}
