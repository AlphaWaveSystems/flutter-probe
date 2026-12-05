package runner

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
)

// shardAllResults is the same two tests run on two devices of a --shard-all run.
func shardAllResults() []TestResult {
	var rs []TestResult
	for shard := 1; shard <= 2; shard++ {
		for _, name := range []string{"login", "checkout"} {
			rs = append(rs, TestResult{TestName: name, File: "tests/a.probe", Passed: true, Row: -1, Shard: shard,
				DeviceID: "emulator-555" + string(rune('3'+shard)), DeviceName: "Pixel " + string(rune('0'+shard))})
		}
	}
	return rs
}

// A --shard-all run has each test once per device. JUnit tools key a case on classname and name, so the shard is part of the classname.
func TestShardAllJUnitCasesAreDistinct(t *testing.T) {
	var buf bytes.Buffer
	rep := NewReporter(FormatJUnit, &buf, false)
	rep.SetJUnitOptions(JUnitOptions{ClassSuffix: "-android"})
	if err := rep.Report(shardAllResults()); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Suites []struct {
			Cases []struct {
				Name      string `xml:"name,attr"`
				Classname string `xml:"classname,attr"`
				Props     []struct {
					Name  string `xml:"name,attr"`
					Value string `xml:"value,attr"`
				} `xml:"properties>property"`
			} `xml:"testcase"`
		} `xml:"testsuite"`
	}
	if err := xml.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("junit does not parse: %v\n%s", err, buf.String())
	}
	seen := map[string]bool{}
	n := 0
	for _, s := range doc.Suites {
		for _, c := range s.Cases {
			n++
			key := c.Classname + "|" + c.Name
			if seen[key] {
				t.Errorf("two cases are %s", key)
			}
			seen[key] = true
			if !strings.HasSuffix(c.Classname, "-android-shard1") && !strings.HasSuffix(c.Classname, "-android-shard2") {
				t.Errorf("classname %q has no -shardN after the suffix", c.Classname)
			}
			hasProp := false
			for _, p := range c.Props {
				hasProp = hasProp || (p.Name == "shard" && (p.Value == "1" || p.Value == "2"))
			}
			if !hasProp {
				t.Errorf("%s has no shard property", key)
			}
		}
	}
	if n != 4 {
		t.Errorf("%d cases, want 4", n)
	}
}

// A result that is not from --shard-all keeps its classname exactly as before.
func TestUnshardedJUnitClassnameIsUnchanged(t *testing.T) {
	var buf bytes.Buffer
	rep := NewReporter(FormatJUnit, &buf, false)
	if err := rep.Report([]TestResult{{TestName: "login", File: "tests/a.probe", Passed: true, Row: -1}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "shard") {
		t.Errorf("an unsharded report mentions a shard:\n%s", buf.String())
	}
}

func TestShardInJSONReport(t *testing.T) {
	var buf bytes.Buffer
	rep := NewReporter(FormatJSON, &buf, false)
	if err := rep.Report(shardAllResults()); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Results []map[string]any `json:"results"`
	}
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Results) != 4 {
		t.Fatalf("%d results, want 4", len(doc.Results))
	}
	for _, r := range doc.Results {
		if s, _ := r["shard"].(float64); s != 1 && s != 2 {
			t.Errorf("result %v has no shard", r)
		}
	}
	var plain bytes.Buffer
	if err := NewReporter(FormatJSON, &plain, false).Report([]TestResult{{TestName: "x", File: "a.probe", Row: -1}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain.String(), `"shard"`) {
		t.Errorf("an unsharded JSON report carries a shard field:\n%s", plain.String())
	}
}

// The crash evidence of one test on two devices of a --shard-all run goes to two folders, so one device's does not overwrite the other's.
func TestShardAllCrashEvidenceFoldersDoNotCollide(t *testing.T) {
	dir := t.TempDir()
	var dirs []string
	for _, dev := range []string{"emulator-5554", "emulator-5556"} {
		r := &Runner{cfg: &config.Config{Reports: dir}, opts: RunOptions{ShardAll: true, DeviceID: dev}}
		c := hostileCrash()
		r.writeCrashFilesFor(c, "a.probe", "checkout dies", 1)
		if len(c.Files) == 0 {
			t.Fatalf("%s wrote no crash files", dev)
		}
		dirs = append(dirs, filepath.Dir(c.Files[0]))
	}
	if dirs[0] == dirs[1] {
		t.Errorf("both devices wrote to %s", dirs[0])
	}
	// without --shard-all the folder is what it was: no device in it
	r := &Runner{cfg: &config.Config{Reports: dir}, opts: RunOptions{DeviceID: "emulator-5554"}}
	c := hostileCrash()
	r.writeCrashFilesFor(c, "a.probe", "checkout dies", 1)
	if got, want := filepath.Base(filepath.Dir(c.Files[0])), crashFolderName("a.probe", "checkout dies", 1); got != want {
		t.Errorf("unsharded folder = %s, want %s", got, want)
	}
}
