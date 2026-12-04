package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// What a large input costs does not depend on its size: the raw text is bounded before any pattern reads it, and one exchange has a
// budget for all its fields.
func TestLargeInputsAreCheap(t *testing.T) {
	big := strings.Repeat("ab=cd; ", 150000) // about a megabyte
	huge := map[string]string{}
	for i := 0; i < 100; i++ {
		huge[fmt.Sprintf("X-Big-%03d", i)] = big
		huge[fmt.Sprintf("Location-%03d", i)] = "https://h.example.test/" + big
	}
	huge["Location"] = "https://h.example.test/?" + big
	e := probelink.HTTPEntry{
		Seq: 1, Method: "GET", URL: "https://h.example.test/p?" + big, Status: 500, Error: "failed " + big,
		RequestHeaders: huge, ResponseHeaders: huge, RequestBody: big[:900000], ResponseBody: big[:900000], RequestBytes: 900000, ResponseBytes: 900000, // under 1 MB, so they are read as text
	}
	a := netApp(&fakeNetClient{res: probelink.HTTPLogResult{Epoch: "e1", Entries: []probelink.HTTPEntry{e}}})
	start := time.Now()
	d, err := a.HTTPExchange("e1", 1)
	took := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("one exchange with 200 headers of 1 MB, two 1 MB bodies, a 1 MB URL and a 1 MB error: %v", took)
	if took > 2*time.Second && !raceEnabled || took > 10*time.Second {
		t.Errorf("took %v", took)
	}
	if len(d.RequestHeaders) != netMaxHeaders || len(d.URL) > 4*netMaxURL {
		t.Errorf("%d headers, URL %d bytes", len(d.RequestHeaders), len(d.URL))
	}
	notShown := 0
	for _, h := range d.RequestHeaders {
		if h.Value == netNotShown {
			notShown++
		}
		if h.Name == "" {
			t.Error("a header lost its name")
		}
	}
	if notShown == 0 {
		t.Error("the exchange budget never ran out")
	}
	// The headers used the budget up, so the bodies that come after them are not read.
	if d.RequestBody.Kind != "limit" || d.ResponseBody.Kind != "limit" || d.RequestBody.Text != "" {
		t.Errorf("bodies after the budget: %q and %q", d.RequestBody.Kind, d.ResponseBody.Kind)
	}

	// The listing: many rows with a very large URL and error each.
	var entries []probelink.HTTPEntry
	for i := 1; i <= 60; i++ {
		entries = append(entries, probelink.HTTPEntry{Seq: i, Method: "GET", URL: "https://h.example.test/p?" + big, Error: big})
	}
	a = netApp(&fakeNetClient{res: probelink.HTTPLogResult{Epoch: "e1", Entries: entries}})
	start = time.Now()
	if _, err := a.HTTPExchanges(NetFilter{}); err != nil {
		t.Fatal(err)
	}
	t.Logf("a listing of 60 rows with a 1 MB URL and a 1 MB error each: %v", time.Since(start))
	if time.Since(start) > 2*time.Second && !raceEnabled || time.Since(start) > 10*time.Second {
		t.Errorf("the listing took %v", time.Since(start))
	}
}

// The cap on the rows of a listing is pinned as a number.
func TestNetRowLimitIsPinned(t *testing.T) {
	if netMaxRows != 500 {
		t.Errorf("rows limit is %d, want 500", netMaxRows)
	}
}

// A list is never null: the page reads it as one, and an exchange with no headers is an empty list.
func TestHeaderListsAreNeverNil(t *testing.T) {
	hs, more := redactHeaders(nil)
	if hs == nil || more != 0 || len(hs) != 0 {
		t.Errorf("headers = %#v, %d", hs, more)
	}
	a := netApp(&fakeNetClient{res: probelink.HTTPLogResult{Epoch: "e", Entries: []probelink.HTTPEntry{{Seq: 1, Method: "GET", URL: "https://h.example.test/"}}}})
	d, err := a.HTTPExchange("e", 1)
	if err != nil || d.RequestHeaders == nil || d.ResponseHeaders == nil {
		t.Errorf("detail %+v, %v", d, err)
	}
	l, _ := a.HTTPExchanges(NetFilter{})
	if l.Rows == nil {
		t.Error("rows are nil")
	}
	empty := netApp(&fakeNetClient{res: probelink.HTTPLogResult{Epoch: "e"}})
	if l, _ := empty.HTTPExchanges(NetFilter{}); l.Rows == nil {
		t.Error("rows of an empty log are nil")
	}
}

// A listing costs what its newest 500 rows cost, not what the whole log costs: the cut is made before any row is redacted. This is counted, not timed:
// the number of entries that are redacted is what the cost is made of, and it does not depend on how busy the machine is.
func TestListingCutsBeforeItRedacts(t *testing.T) {
	big := strings.Repeat("ab=cd; ", 20) // 140 bytes: the count does not depend on the size, and redacting a row costs far more under -race than it does here
	var entries []probelink.HTTPEntry
	for i := 1; i <= 1000; i++ {
		entries = append(entries, probelink.HTTPEntry{Seq: i, Method: "GET", URL: "https://h.example.test/p?" + big, Error: big, Status: 200})
	}
	a := netApp(&fakeNetClient{res: probelink.HTTPLogResult{Epoch: "e", Latest: 1000, Entries: entries}})
	redacted := 0
	netRowRedacted = func() { redacted++ }
	defer func() { netRowRedacted = nil }()
	start := time.Now()
	l, err := a.HTTPExchanges(NetFilter{})
	took := time.Since(start)
	if err != nil || l.Total != 1000 || l.Shown != netMaxRows || l.Rows[0].Seq != 501 || l.Rows[netMaxRows-1].Seq != 1000 {
		t.Fatalf("total %d shown %d: %v", l.Total, l.Shown, err)
	}
	t.Logf("a listing of 1,000 entries of 140 bytes: %v, %d redacted", took, redacted)
	if redacted != netMaxRows {
		t.Errorf("%d entries were redacted for a listing of %d rows: the log is redacted before the cut", redacted, netMaxRows)
	}
	if took > 120*time.Second { // a backstop for a hang, not a measure of speed
		t.Errorf("the listing took %v", took)
	}
	// With a filter the newest rows are read first and the scan has a limit.
	var many []probelink.HTTPEntry
	for i := 1; i <= netMaxScan+1000; i++ {
		many = append(many, probelink.HTTPEntry{Seq: i, Method: "GET", URL: fmt.Sprintf("https://h.example.test/p%d", i), Status: 200})
	}
	f := netApp(&fakeNetClient{res: probelink.HTTPLogResult{Epoch: "e", Entries: many}})
	l, _ = f.HTTPExchanges(NetFilter{Text: "p"})
	if l.Total != netMaxScan || l.Shown != netMaxRows || l.Rows[netMaxRows-1].Seq != netMaxScan+1000 {
		t.Errorf("filtered: total %d shown %d last %d", l.Total, l.Shown, l.Rows[len(l.Rows)-1].Seq)
	}
	l, _ = f.HTTPExchanges(NetFilter{Text: "p9999"}) // older than the newest 5,000: not looked at
	if l.Shown != 0 || l.Rows == nil {
		t.Errorf("an entry beyond the scan limit matched: %+v", l)
	}
}
