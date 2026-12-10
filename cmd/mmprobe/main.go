// Command mmprobe checks how `makemkvcon guiserver` behaves on a real disc
// (step 0 of the guiserver migration plan; protocol: docs/makemkv-guiserver-protocol.md). It prints a report; with
// -export it also saves one title with a custom track order and attribute
// edits, then dumps the result with `mkvmerge -J`.
//
// Run inside the container, e.g.:
//
//	/app/mmprobe -source /bd_input/Disc -playlist 00800.MPLS
//	/app/mmprobe -source /bd_input/Disc.iso -playlist 00800.MPLS -export -out /remux/mmprobe
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	makemkv "github.com/guowanghushifu/mkv-maker/internal/media/makemkv"
	"github.com/guowanghushifu/mkv-maker/internal/media/makemkv/guiserver"
)

func main() {
	source := flag.String("source", "", "BDMV folder (disc root or BDMV) or .iso")
	playlist := flag.String("playlist", "", "playlist to inspect, e.g. 00800.MPLS")
	binary := flag.String("binary", "/opt/makemkv/bin/makemkvcon", "makemkvcon path")
	home := flag.String("home", "/config", "HOME for makemkvcon (settings.conf location)")
	profile := flag.String("profile", "Keep All But No Core", "profile to select before opening")
	expert := flag.Bool("expert", false, "enable expert mode in memory first (use -home with a copy of the config: it may be saved on exit)")
	export := flag.Bool("export", false, "save the title with reversed audio order and test attribute writes")
	out := flag.String("out", "", "empty directory for -export output")
	flag.Parse()
	if *source == "" || *playlist == "" || (*export && *out == "") {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*source, *playlist, *binary, *home, *profile, *expert, *export, *out); err != nil {
		fmt.Println("FAILED:", err)
		os.Exit(1)
	}
}

func run(source, playlist, binary, home, profileName string, expert, export bool, out string) error {
	var expire *time.Time
	if v := strings.TrimSpace(os.Getenv("MAKEMKV_EXPIRE_DATE")); v != "" && strings.TrimSpace(os.Getenv("MAKEMKV_PAID_KEY")) == "" {
		if d, err := time.ParseInLocation("2006-01-02", v, time.Local); err == nil {
			expire = &d
		}
	}
	override := makemkv.NewCommandDateOverride(expire)

	started := time.Now()
	sess, err := makemkv.RunWithCommandDateOverride(override, context.Background(), func(context.Context) (*guiserver.Session, error) {
		return guiserver.Start(guiserver.Options{
			Binary:   binary,
			Env:      append(os.Environ(), "HOME="+home),
			OnStderr: func(line string) { fmt.Println("  [stderr]", line) },
		})
	})
	if err != nil {
		return fmt.Errorf("[a] handshake: %w", err)
	}
	defer func() { fmt.Println("close:", sess.Close(10*time.Second)) }()
	sess.OnMessage = func(m guiserver.Message) { fmt.Printf("  [msg %d flags=%d] %s\n", m.Code, m.Flags, m.Text) }
	fmt.Printf("[a] handshake OK in %s\n", time.Since(started).Round(time.Millisecond))

	for _, s := range []struct {
		name string
		id   uint32
	}{{"version", guiserver.AppStrVersion}, {"keyType", guiserver.AppStrKeyType}, {"keyExpiration", guiserver.AppStrKeyExpiration},
		{"progExpiration", guiserver.AppStrProgExpiration}, {"progExpired", guiserver.AppStrProgExpired}, {"expertMode", guiserver.AppStrExpertMode}} {
		v, ok, err := sess.AppGetString(s.id, 0, 0)
		fmt.Printf("[f] %-15s %q set=%v err=%v\n", s.name, v, ok, err)
	}
	fmt.Println("[-] language table:", errText(sess.LoadLanguageTable()))

	if expert {
		fmt.Println("[e] SetSettingInt(app_ExpertMode=1):", errText(sess.SetSettingInt(guiserver.SettingExpertMode, 1)))
		restart, set, _ := sess.AppGetString(guiserver.AppStrRestartRequired, 0, 0)
		mode, _, _ := sess.AppGetString(guiserver.AppStrExpertMode, 0, 0)
		fmt.Printf("[e] restartRequired=%q (set=%v) expertMode now %q\n", restart, set, mode)
	}

	profiles, err := sess.Profiles()
	fmt.Printf("[h] profiles %q err=%v\n", profiles, err)
	for i, name := range profiles {
		if strings.EqualFold(strings.TrimSpace(name), profileName) {
			active, err := sess.SetProfile(i)
			fmt.Printf("[h] SetProfile(%d %q) -> %d err=%v\n", i, name, active, err)
		}
	}

	openPath := openPathFor(source)
	mark := sess.Mark()
	openStart := time.Now()
	if err := makemkvOpen(override, sess, openPath); err != nil {
		return fmt.Errorf("[a] OpenFile(%s): %w", openPath, err)
	}
	if err := sess.WaitJob(context.Background(), mark); err != nil {
		return fmt.Errorf("[a] scan: %w", err)
	}
	titles := sess.Titles()
	fmt.Printf("[a] opened %s in %s: %d titles\n", openPath, time.Since(openStart).Round(time.Second), len(titles))

	want := strings.ToUpper(strings.TrimSpace(playlist))
	target := -1
	for i, t := range titles {
		src, _ := sess.Info(t.Handle, guiserver.AttrSourceFileName)
		outName, _ := sess.Info(t.Handle, guiserver.AttrOutputFileName)
		fmt.Printf("    title %d %s tracks=%d outputFileName=%q writable=%v\n", i, src.Text, len(t.Tracks), outName.Text, outName.Writable)
		if strings.EqualFold(src.Text, want) {
			target = i
		}
	}
	if target < 0 {
		return fmt.Errorf("playlist %s not found", want)
	}

	title := titles[target]
	var audio []int
	firstSubtitle := -1
	fmt.Println("[b-e] tracks of", want)
	for j, h := range title.Tracks {
		typ, _ := sess.Info(h, guiserver.AttrType)
		flags, _ := sess.Info(h, guiserver.AttrStreamFlags)
		on, _ := sess.Enabled(h)
		fmt.Printf("  #%d type=%d(%s) enabled=%v flags=%s\n", j, typ.Code, typ.Text, on, flags.Text)
		for _, attr := range []uint32{guiserver.AttrName, guiserver.AttrLangCode, guiserver.AttrCodecID, guiserver.AttrCodecShort,
			guiserver.AttrAudioChannelLayout, guiserver.AttrTreeInfo, guiserver.AttrOrderWeight, guiserver.AttrMkvFlags, guiserver.AttrMkvFlagsText} {
			v, _ := sess.Info(h, attr)
			fmt.Printf("      attr %-2d present=%-5v writable=%-5v code=%-5d %q\n", attr, v.Present, v.Writable, v.Code, v.Text)
		}
		derived, _ := strconv.ParseUint(flags.Text, 10, 64)
		if derived&2048 != 0 {
			continue
		}
		switch typ.Code {
		case guiserver.TypeCodeAudio:
			audio = append(audio, j)
		case guiserver.TypeCodeSubtitles:
			if firstSubtitle < 0 {
				firstSubtitle = j
			}
		}
	}
	if !export {
		return nil
	}
	return probeExport(sess, titles, target, audio, firstSubtitle, out)
}

func probeExport(sess *guiserver.Session, titles []guiserver.Title, target int, audio []int, subtitle int, out string) error {
	if len(audio) < 2 {
		return fmt.Errorf("[b] need two non-derived audio tracks to test ordering, have %d", len(audio))
	}
	title := titles[target]
	for i, t := range titles {
		if err := sess.SetEnabled(t.Handle, i == target); err != nil {
			return err
		}
	}
	keep := map[int]bool{0: true, audio[0]: true, audio[1]: true, subtitle: subtitle >= 0}
	for j, h := range title.Tracks {
		if err := sess.SetEnabled(h, keep[j]); err != nil {
			return err
		}
	}
	// [b] reversed audio order: weights video=1, audio[1]=2, audio[0]=3, subtitle=4
	order := []int{0, audio[1], audio[0]}
	if subtitle >= 0 {
		order = append(order, subtitle)
	}
	for k, j := range order {
		refresh, err := sess.SetInfo(title.Tracks[j], guiserver.AttrOrderWeight, strconv.Itoa(k+1))
		v, _ := sess.Info(title.Tracks[j], guiserver.AttrOrderWeight)
		fmt.Printf("[b] weight #%d := %d refresh=%d err=%v readback=%q\n", j, k+1, refresh, err, v.Text)
	}
	// [d]/[e] language and name writes on the first audio track
	first := title.Tracks[audio[0]]
	for _, w := range []struct {
		attr  uint32
		value string
	}{{guiserver.AttrLangCode, "zh-Hans"}, {guiserver.AttrName, "mmprobe name test"}} {
		refresh, err := sess.SetInfo(first, w.attr, w.value)
		v, _ := sess.Info(first, w.attr)
		fmt.Printf("[d/e] attr %d := %q refresh=%d err=%v readback=%q\n", w.attr, w.value, refresh, err, v.Text)
	}
	// [c] flags after selection changes
	for _, j := range order {
		f, _ := sess.Info(title.Tracks[j], guiserver.AttrMkvFlags)
		ft, _ := sess.Info(title.Tracks[j], guiserver.AttrMkvFlagsText)
		fmt.Printf("[c] #%d mkvFlags=%q (writable=%v) text=%q\n", j, f.Text, f.Writable, ft.Text)
	}
	// [g] output file name
	refresh, err := sess.SetInfo(title.Handle, guiserver.AttrOutputFileName, "mmprobe-output.mkv")
	fmt.Printf("[g] outputFileName := mmprobe-output.mkv refresh=%d err=%v\n", refresh, err)

	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	if err := sess.SetOutputFolder(out); err != nil {
		return err
	}
	last := -1
	sess.OnProgress = func(v uint32) {
		if p := int(uint64(v) * 100 / guiserver.ProgressMax); p/10 != last/10 {
			last = p
			fmt.Printf("  progress %d%%\n", p)
		}
	}
	mark := sess.Mark()
	started := time.Now()
	if err := sess.SaveAllSelectedTitlesToMkv(); err != nil {
		return err
	}
	if err := sess.WaitJob(context.Background(), mark); err != nil {
		return err
	}
	fmt.Printf("[a] save finished in %s, error boxes: %d\n", time.Since(started).Round(time.Second), len(sess.TakeErrorBoxes()))

	files, _ := filepath.Glob(filepath.Join(out, "*.mkv"))
	fmt.Printf("[g] files in %s: %q\n", out, files)
	for _, f := range files {
		raw, err := exec.Command("mkvmerge", "-J", f).Output()
		if err != nil {
			fmt.Println("mkvmerge -J:", err)
			continue
		}
		var id struct {
			Tracks []struct {
				Type       string         `json:"type"`
				CodecID    string         `json:"codec_id"`
				Properties map[string]any `json:"properties"`
			} `json:"tracks"`
		}
		_ = json.Unmarshal(raw, &id)
		for _, t := range id.Tracks {
			p := t.Properties
			fmt.Printf("  %-9s %-18s lang=%v ietf=%v name=%q default=%v forced=%v\n", t.Type, t.CodecID,
				p["language"], p["language_ietf"], p["track_name"], p["default_track"], p["forced_track"])
		}
	}
	return nil
}

func makemkvOpen(override makemkv.CommandDateOverride, sess *guiserver.Session, path string) error {
	_, err := makemkv.RunWithCommandDateOverride(override, context.Background(), func(context.Context) (struct{}, error) {
		return struct{}{}, sess.OpenFile(path)
	})
	return err
}

func openPathFor(source string) string {
	if strings.EqualFold(filepath.Ext(source), ".iso") {
		return source
	}
	if !strings.EqualFold(filepath.Base(source), "BDMV") {
		source = filepath.Join(source, "BDMV")
	}
	return filepath.Join(source, "index.bdmv")
}

func errText(err error) string {
	if err == nil {
		return "ok"
	}
	return err.Error()
}
