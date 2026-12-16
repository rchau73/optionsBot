package tests

import (
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The video manifest coverage test (#611, epic E11): every storyboard has an
// entry in docs/product/education/videos.json, every tip's video id resolves
// and lists the tip, and every caption file is plain words (the rules of the
// tips, #492: sentences of 25 words or fewer, no undefined jargon, no promised
// return). Nothing here records or publishes a video.

const maxVideoSeconds = 90

type video struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Task        string   `json:"task"`
	DurationSec int      `json:"duration_sec"`
	Captions    string   `json:"captions"`
	Tips        []string `json:"tips"`
	Status      string   `json:"status"`
	URL         string   `json:"url"`
}

func loadVideos(t *testing.T) map[string]video {
	t.Helper()
	var videos map[string]video
	if err := json.Unmarshal(readRepoFile(t, "docs/product/education/videos.json"), &videos); err != nil {
		t.Fatal(err)
	}
	return videos
}

// captionText is the spoken text of a WebVTT file: no header, no cue times.
func captionText(vtt string) []string {
	var out []string
	for _, line := range strings.Split(vtt, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == "WEBVTT" || strings.Contains(line, "-->") {
			continue
		}
		out = append(out, line)
	}
	return out
}

// videosCoverage returns every problem of the manifest; captions maps a
// captions path to the file's content.
func videosCoverage(videos map[string]video, storyboards map[string]bool, tips map[string]tip, g map[string]glossaryTip, captions map[string]string) []string {
	defined := glossaryIndex(g)
	var out []string
	for id := range storyboards {
		if _, ok := videos[id]; !ok {
			out = append(out, id+": the storyboard has no entry in videos.json")
		}
	}
	for id, v := range videos {
		if !storyboards[id] {
			out = append(out, id+": videos.json entry has no storyboard in video-storyboards.md")
		}
		if v.ID != id {
			out = append(out, id+": id field is \""+v.ID+"\"")
		}
		if strings.TrimSpace(v.Title) == "" {
			out = append(out, id+": no title")
		}
		if strings.TrimSpace(v.Task) == "" {
			out = append(out, id+": no task")
		} else if len(longTipSentences(v.Task)) > 0 || strings.Contains(strings.ToLower(v.Task), " and then ") {
			out = append(out, id+": task is not one short sentence")
		}
		if v.DurationSec <= 0 || v.DurationSec > maxVideoSeconds {
			out = append(out, id+": duration_sec must be 1-90")
		}
		if v.Status != "storyboard" && v.Status != "recorded" {
			out = append(out, id+": status must be storyboard or recorded")
		}
		if v.Status == "storyboard" && v.URL != "" {
			out = append(out, id+": an unrecorded video has no file URL")
		}
		if v.Status == "recorded" {
			if strings.TrimSpace(v.URL) == "" {
				out = append(out, id+": status recorded needs a file URL or path")
			}
			if len(captionText(captions[v.Captions])) == 0 {
				out = append(out, id+": status recorded needs a caption file with text")
			}
		}
		content, ok := captions[v.Captions]
		if v.Captions == "" || !ok {
			out = append(out, id+": captions file \""+v.Captions+"\" not found")
		}
		for _, line := range captionText(content) {
			out = append(out, tipProblems(id+" captions", line, id, defined)...)
		}
		for _, key := range v.Tips {
			if tips[key].Video != id {
				out = append(out, id+": lists tip "+key+", which does not name this video")
			}
		}
	}
	for key, tp := range tips {
		if tp.Video == "" {
			continue
		}
		v, ok := videos[tp.Video]
		if !ok {
			out = append(out, key+": video "+tp.Video+" is not in videos.json")
			continue
		}
		listed := false
		for _, k := range v.Tips {
			listed = listed || k == key
		}
		if !listed {
			out = append(out, key+": "+tp.Video+" does not list this tip in its tips field")
		}
	}
	sort.Strings(out)
	return out
}

func readCaptions(t *testing.T, videos map[string]video) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, v := range videos {
		if !regexp.MustCompile(`^docs/product/education/captions/video\.\w+\.vtt$`).MatchString(v.Captions) {
			continue
		}
		files[v.Captions] = string(readRepoFile(t, v.Captions))
	}
	return files
}

// Scenarios: every storyboard has a manifest entry; every tip's video id
// resolves; captions are plain.
func TestVideos_ManifestCoversStoryboardsTipsAndCaptions(t *testing.T) {
	videos := loadVideos(t)
	problems := videosCoverage(videos, storyboardVideos(t), loadTips(t), loadGlossaryTips(t), readCaptions(t, videos))
	if len(problems) > 0 {
		t.Errorf("video manifest problems:\n%s", strings.Join(problems, "\n"))
	}
}

func TestVideos_FileIsInAlphabeticalOrder(t *testing.T) {
	raw := string(readRepoFile(t, "docs/product/education/videos.json"))
	var ids []string
	for _, m := range regexp.MustCompile(`(?m)^  "(video\.\w+)": \{`).FindAllStringSubmatch(raw, -1) {
		ids = append(ids, m[1])
	}
	if len(ids) == 0 || !sort.StringsAreSorted(ids) {
		t.Errorf("videos.json keys must stay in alphabetical order: %v", ids)
	}
	var fields []string
	for _, m := range regexp.MustCompile(`(?m)^    "(\w+)": `).FindAllStringSubmatch(raw, -1) {
		fields = append(fields, m[1])
	}
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] != "title" && fields[i] > fields[i+1] { // "title" ends an entry
			t.Errorf("videos.json fields must be alphabetical: %q before %q", fields[i], fields[i+1])
		}
	}
}

func TestVideos_CoverageFailuresNameTheCulprit(t *testing.T) {
	g := map[string]glossaryTip{"delta": {Short: "How far.", RiskIncome: "More."}}
	good := video{ID: "video.a", Title: "A", Task: "Do one thing.", DurationSec: 60, Captions: "c.vtt", Tips: []string{"k"}, Status: "storyboard"}
	vtt := "WEBVTT\n\n00:00:00.000 --> 00:00:05.000\nA plain line.\n"
	run := func(mod func(*video), caption string, tipVideo string, storyboards map[string]bool) string {
		v := good
		mod(&v)
		return strings.Join(videosCoverage(map[string]video{"video.a": v}, storyboards, map[string]tip{"k": {Video: tipVideo}}, g, map[string]string{"c.vtt": caption}), "\n")
	}
	sb := map[string]bool{"video.a": true}
	if got := run(func(*video) {}, vtt, "video.a", sb); got != "" {
		t.Fatalf("a clean manifest must pass, got %s", got)
	}
	cases := []struct {
		name, got, want string
	}{
		{"storyboard without entry", run(func(*video) {}, vtt, "video.a", map[string]bool{"video.a": true, "video.b": true}), "video.b: the storyboard has no entry"},
		{"entry without storyboard", run(func(*video) {}, vtt, "video.a", map[string]bool{}), "video.a: videos.json entry has no storyboard"},
		{"over 90 s", run(func(v *video) { v.DurationSec = 91 }, vtt, "video.a", sb), "duration_sec must be 1-90"},
		{"no title", run(func(v *video) { v.Title = " " }, vtt, "video.a", sb), "no title"},
		{"no captions path", run(func(v *video) { v.Captions = "" }, vtt, "video.a", sb), "captions file"},
		{"url while unrecorded", run(func(v *video) { v.URL = "https://x/y.mp4" }, vtt, "video.a", sb), "no file URL"},
		{"tip names an unknown video", run(func(*video) {}, vtt, "video.zzz", sb), "k: video video.zzz is not in videos.json"},
		{"tip not listed", run(func(v *video) { v.Tips = nil }, vtt, "video.a", sb), "does not list this tip"},
		{"long caption sentence", run(func(*video) {}, "WEBVTT\n\n00:00:00.000 --> 00:00:05.000\n"+strings.Repeat("word ", 26)+"end.\n", "video.a", sb), "sentence over 25 words"},
		{"undefined jargon", run(func(*video) {}, "WEBVTT\n\n00:00:00.000 --> 00:00:05.000\nWatch the vega.\n", "video.a", sb), "uses \"vega\""},
		{"recorded without a file", run(func(v *video) { v.Status = "recorded" }, vtt, "video.a", sb), "video.a: status recorded needs a file URL"},
		{"recorded without caption text", run(func(v *video) { v.Status = "recorded"; v.URL = "x.mp4" }, "WEBVTT\n", "video.a", sb), "video.a: status recorded needs a caption file"},
		{"recorded over 90 s", run(func(v *video) { v.Status = "recorded"; v.URL = "x.mp4"; v.DurationSec = 95 }, vtt, "video.a", sb), "video.a: duration_sec must be 1-90"},
		{"promised return", run(func(*video) {}, "WEBVTT\n\n00:00:00.000 --> 00:00:05.000\nIt is risk-free.\n", "video.a", sb), "promises or implies a return"},
	}
	for _, c := range cases {
		if !strings.Contains(c.got, c.want) {
			t.Errorf("%s: want a problem containing %q, got:\n%s", c.name, c.want, c.got)
		}
	}
}

// The recording kit (#935): a sheet per video with a scenario, ordered shots
// with seconds, voice-over equal to the caption file, and a not-to-show list.
var kitShot = regexp.MustCompile(`^(\d+)\. \((\d+) s\) .*Say: "([^"]+)"$`)

func kitProblems(kit string, ids []string, captions map[string]string, defined map[string]bool) []string {
	var out []string
	sections := map[string][]string{}
	cur := ""
	for _, line := range strings.Split(kit, "\n") {
		if strings.HasPrefix(line, "## ") {
			cur = strings.TrimPrefix(line, "## ")
		}
		sections[cur] = append(sections[cur], line)
	}
	for _, id := range ids {
		lines, ok := sections[id]
		if !ok {
			out = append(out, id+": no section in recording-kit.md")
			continue
		}
		body := strings.Join(lines, "\n")
		for _, need := range []string{"**Scenario:** `go run ./cmd/monitor-demo", "### Shots", "### Not to show"} {
			if !strings.Contains(body, need) {
				out = append(out, id+": kit section lacks "+need)
			}
		}
		if !strings.Contains(body, "captions/"+id+".vtt") {
			out = append(out, id+": kit section does not name its caption file")
		}
		total, n := 0, 0
		var spoken []string
		for _, line := range lines {
			m := kitShot.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			n++
			if m[1] != strconv.Itoa(n) {
				out = append(out, id+": shots are not numbered in order at "+m[1])
			}
			sec, _ := strconv.Atoi(m[2])
			total += sec
			spoken = append(spoken, m[3])
			out = append(out, tipProblems(id+" kit voice-over", m[3], id, defined)...)
		}
		if n == 0 {
			out = append(out, id+": kit section has no shots")
		}
		if total > maxVideoSeconds {
			out = append(out, id+": shots add up to "+strconv.Itoa(total)+" s, over 90")
		}
		if strings.Join(spoken, " ") != strings.Join(captionText(captions[id]), " ") {
			out = append(out, id+": kit voice-over differs from captions/"+id+".vtt")
		}
	}
	return out
}

func TestVideos_RecordingKitCoversTheFirstThree(t *testing.T) {
	ids := []string{"video.margin_bar", "video.position_worst_case", "video.read_summary"}
	videos := loadVideos(t)
	caps := map[string]string{}
	for _, id := range ids {
		caps[id] = string(readRepoFile(t, videos[id].Captions))
	}
	kit := string(readRepoFile(t, "docs/product/education/recording-kit.md"))
	if p := kitProblems(kit, ids, caps, glossaryIndex(loadGlossaryTips(t))); len(p) > 0 {
		t.Errorf("recording kit problems:\n%s", strings.Join(p, "\n"))
	}
}

func TestVideos_RecordingKitFailuresNameTheVideo(t *testing.T) {
	good := "## video.a\n- **Scenario:** `go run ./cmd/monitor-demo`\n- captions/video.a.vtt\n### Shots\n1. (50 s) On screen: x. Say: \"A plain line.\"\n### Not to show\n"
	caps := map[string]string{"video.a": "WEBVTT\n\n00:00:00.000 --> 00:00:05.000\nA plain line.\n"}
	if p := kitProblems(good, []string{"video.a"}, caps, nil); len(p) > 0 {
		t.Fatalf("clean kit must pass: %v", p)
	}
	over := strings.Replace(good, "50 s", "95 s", 1)
	if p := strings.Join(kitProblems(over, []string{"video.a"}, caps, nil), "\n"); !strings.Contains(p, "video.a: shots add up to 95 s") {
		t.Errorf("over 90: %s", p)
	}
	if p := strings.Join(kitProblems(good, []string{"video.a", "video.b"}, caps, nil), "\n"); !strings.Contains(p, "video.b: no section") {
		t.Errorf("missing section: %s", p)
	}
}
