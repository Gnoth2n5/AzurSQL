package sysmem

import (
	"slices"
	"testing"
)

func TestCollectProcessTree(t *testing.T) {
	parentOf := map[uint32]uint32{
		100: 1,   // root
		200: 100, // direct child 1
		201: 100, // direct child 2
		300: 200, // grandchild
		301: 300, // great-grandchild
		999: 1,   // sibling / unrelated
		888: 999, // unrelated child
	}

	got := CollectProcessTree(100, parentOf)
	slices.Sort(got)
	want := []uint32{100, 200, 201, 300, 301}
	if !slices.Equal(got, want) {
		t.Fatalf("CollectProcessTree mismatch: got %v want %v", got, want)
	}

	// Cycle guard
	cyclic := map[uint32]uint32{
		10: 20,
		20: 10,
		30: 20,
	}
	gotCyclic := CollectProcessTree(10, cyclic)
	slices.Sort(gotCyclic)
	wantCyclic := []uint32{10, 20, 30}
	if !slices.Equal(gotCyclic, wantCyclic) {
		t.Fatalf("CollectProcessTree cycle mismatch: got %v want %v", gotCyclic, wantCyclic)
	}
}

func TestCollectProcessForest(t *testing.T) {
	parentOf := map[uint32]uint32{
		100: 1,   // AzurSQL.exe
		200: 100, // webview-host.exe (direct child)
		500: 999, // detached Wails msedgewebview2.exe (parent 999 already exited)
		501: 500, // GPU
		502: 500, // Renderer
		600: 888, // detached mini-web msedgewebview2.exe
		601: 600, // mini-web Renderer
		700: 777, // unrelated Teams msedgewebview2.exe
		701: 700, // unrelated Teams Renderer
	}

	// Also pass overlapping child 501 to confirm deduplication.
	got := CollectProcessForest(100, []uint32{500, 600, 501, 200}, parentOf)
	if len(got) == 0 || got[0] != 100 {
		t.Fatalf("expected root PID 100 at index 0, got %v", got)
	}
	slices.Sort(got)
	want := []uint32{100, 200, 500, 501, 502, 600, 601}
	if !slices.Equal(got, want) {
		t.Fatalf("CollectProcessForest mismatch: got %v want %v", got, want)
	}
}

func TestMatchesWebViewCommandLine(t *testing.T) {
	dataDirs := []string{`D:\App\Build\AzurSQL-win64-portable\data`}
	cases := []struct {
		name string
		cmd  string
		exe  string
		dirs []string
		want bool
	}{
		{
			name: "wails unquoted exe name",
			cmd:  `"C:\Program Files (x86)\Microsoft\EdgeWebView\Application\msedgewebview2.exe" --embedded-browser-webview=1 --webview-exe-name=AzurSQL.exe --user-data-dir="C:\Users\me\AppData\Roaming\AzurSQL.exe"`,
			exe:  "AzurSQL.exe",
			dirs: dataDirs,
			want: true,
		},
		{
			name: "wails quoted exe name case insensitive",
			cmd:  `msedgewebview2.exe --webview-exe-name="azursql.exe" --type=gpu-process`,
			exe:  "AzurSQL.exe",
			dirs: dataDirs,
			want: true,
		},
		{
			name: "mini-web user-data-dir inside portable data dir",
			cmd:  `msedgewebview2.exe --embedded-browser-webview=1 --webview-exe-name=webview-host.exe --user-data-dir="D:/App/Build/AzurSQL-win64-portable/data/plugins/mini-web/webview-profile/EBWebView"`,
			exe:  "AzurSQL.exe",
			dirs: dataDirs,
			want: true,
		},
		{
			name: "reject unrelated teams webview",
			cmd:  `msedgewebview2.exe --embedded-browser-webview=1 --webview-exe-name=ms-teams.exe --user-data-dir="C:\Users\me\AppData\Local\Packages\MSTeams\EBWebView"`,
			exe:  "AzurSQL.exe",
			dirs: dataDirs,
			want: false,
		},
		{
			name: "reject sibling data2 prefix",
			cmd:  `msedgewebview2.exe --webview-exe-name=other.exe --user-data-dir="D:\App\Build\AzurSQL-win64-portable\data2\EBWebView"`,
			exe:  "AzurSQL.exe",
			dirs: dataDirs,
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MatchesWebViewCommandLine(tc.cmd, tc.exe, tc.dirs); got != tc.want {
				t.Fatalf("MatchesWebViewCommandLine(%q) = %v, want %v", tc.cmd, got, tc.want)
			}
		})
	}
}

func TestSampleProcessTreeMemory(t *testing.T) {
	u := SampleProcessTreeMemory()
	if u.TotalBytes == 0 {
		t.Fatalf("expected TotalBytes > 0, got %+v", u)
	}
	if u.AppBytes == 0 {
		t.Fatalf("expected AppBytes > 0, got %+v", u)
	}
	if u.TotalBytes != u.AppBytes+u.WebViewBytes {
		t.Fatalf("expected TotalBytes == AppBytes + WebViewBytes, got %+v", u)
	}
}
