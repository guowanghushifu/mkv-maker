package guiserver_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/guowanghushifu/mkv-maker/internal/media/makemkv/guiserver"
	"github.com/guowanghushifu/mkv-maker/internal/media/makemkv/guiserver/guiservertest"
)

func sampleServer() *guiservertest.Server {
	return &guiservertest.Server{
		Profiles: []string{"Default", "Keep All But No Core"},
		Lang:     map[uint32]string{guiserver.TypeCodeVideo: "Video", guiserver.TypeCodeAudio: "Audio", 7001: "English"},
		Titles: []*guiservertest.Title{
			{Source: "00001.mpls", Enabled: true, Tracks: []*guiservertest.Track{{Enabled: true}}},
			{Source: "00800.mpls", Enabled: true, Tracks: []*guiservertest.Track{
				{Enabled: true, Codes: map[uint32]uint32{guiserver.AttrType: guiserver.TypeCodeVideo}},
				{Enabled: true,
					Codes:    map[uint32]uint32{guiserver.AttrType: guiserver.TypeCodeAudio, guiserver.AttrLangName: 7001},
					Attrs:    map[uint32]string{guiserver.AttrLangCode: "eng", guiserver.AttrOrderWeight: "0"},
					Writable: map[uint32]bool{guiserver.AttrOrderWeight: true}},
			}},
		},
	}
}

func connect(t *testing.T, srv *guiservertest.Server) *guiserver.Session {
	t.Helper()
	sess, err := srv.Connect()
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close(time.Second) })
	return sess
}

func openAndWait(t *testing.T, sess *guiserver.Session, path string) {
	t.Helper()
	mark := sess.Mark()
	if err := sess.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sess.WaitJob(ctx, mark); err != nil {
		t.Fatalf("wait open: %v", err)
	}
}

func TestOpenFileBuildsTitleTree(t *testing.T) {
	srv := sampleServer()
	sess := connect(t, srv)
	openAndWait(t, sess, "/bd/Disc/BDMV/index.bdmv")

	if srv.Opened != "/bd/Disc/BDMV/index.bdmv" {
		t.Fatalf("opened %q", srv.Opened)
	}
	titles := sess.Titles()
	if len(titles) != 2 || len(titles[1].Tracks) != 2 || titles[1].Tracks[1] == 0 {
		t.Fatalf("unexpected tree %+v", titles)
	}
	v, err := sess.Info(titles[1].Handle, guiserver.AttrSourceFileName)
	if err != nil || v.Text != "00800.mpls" {
		t.Fatalf("source file name %+v %v", v, err)
	}
}

func TestInfoResolvesStringCodesAndWritability(t *testing.T) {
	srv := sampleServer()
	sess := connect(t, srv)
	if err := sess.LoadLanguageTable(); err != nil {
		t.Fatal(err)
	}
	openAndWait(t, sess, "/x.iso")
	track := sess.Titles()[1].Tracks[1]

	typ, _ := sess.Info(track, guiserver.AttrType)
	if typ.Code != guiserver.TypeCodeAudio || typ.Text != "Audio" {
		t.Fatalf("type %+v", typ)
	}
	lang, _ := sess.Info(track, guiserver.AttrLangName)
	if lang.Text != "English" {
		t.Fatalf("lang name %+v", lang)
	}
	weight, _ := sess.Info(track, guiserver.AttrOrderWeight)
	if !weight.Present || weight.Text != "0" || !weight.Writable {
		t.Fatalf("weight %+v", weight)
	}
	missing, _ := sess.Info(track, guiserver.AttrCodecID)
	if missing.Present {
		t.Fatalf("expected absent attribute, got %+v", missing)
	}
}

func TestSetEnabledAndSetInfo(t *testing.T) {
	srv := sampleServer()
	sess := connect(t, srv)
	openAndWait(t, sess, "/x.iso")
	titles := sess.Titles()

	if err := sess.SetEnabled(titles[0].Handle, false); err != nil {
		t.Fatal(err)
	}
	if err := sess.SetEnabled(titles[1].Tracks[1], false); err != nil {
		t.Fatal(err)
	}
	if srv.Titles[0].Enabled || srv.TrackEnabled(1, 1) {
		t.Fatal("expected items to be disabled")
	}
	if on, _ := sess.Enabled(titles[1].Tracks[0]); !on {
		t.Fatal("video track should stay enabled")
	}
	refresh, err := sess.SetInfo(titles[1].Tracks[1], guiserver.AttrOrderWeight, "5")
	if err != nil || refresh != 1 {
		t.Fatalf("set info refresh=%d err=%v", refresh, err)
	}
	if got := srv.Titles[1].Tracks[1].Attrs[guiserver.AttrOrderWeight]; got != "5" {
		t.Fatalf("weight stored %q", got)
	}
}

func TestSaveReportsProgressMessagesAndAnswersQuestionsNo(t *testing.T) {
	srv := sampleServer()
	srv.OnSave = func(_ *guiservertest.Server, folder string) []guiservertest.Callback {
		return []guiservertest.Callback{
			guiservertest.TotalBar(guiserver.ProgressMax / 2),
			guiservertest.Message(5001, 0, "Saving title"),
			guiservertest.Message(5002, 776, "Overwrite?"),
			guiservertest.Message(5003, 64, "hidden"),
			guiservertest.TotalBar(guiserver.ProgressMax),
			guiservertest.Message(5036, 516, "Copy complete. 0 titles saved, 1 failed."),
		}
	}
	sess := connect(t, srv)
	var messages []string
	var progress []uint32
	sess.OnMessage = func(m guiserver.Message) { messages = append(messages, m.Text) }
	sess.OnProgress = func(v uint32) { progress = append(progress, v) }
	openAndWait(t, sess, "/x.iso")

	if err := sess.SetOutputFolder("/out/tmp"); err != nil {
		t.Fatal(err)
	}
	mark := sess.Mark()
	if err := sess.SaveAllSelectedTitlesToMkv(); err != nil {
		t.Fatal(err)
	}
	if err := sess.WaitJob(context.Background(), mark); err != nil {
		t.Fatal(err)
	}
	if srv.OutputFolder != "/out/tmp" {
		t.Fatalf("output folder %q", srv.OutputFolder)
	}
	if len(progress) != 2 || progress[1] != guiserver.ProgressMax {
		t.Fatalf("progress %v", progress)
	}
	if strings.Join(messages, "|") != "Saving title|Overwrite? [auto-answered NO]|Copy complete. 0 titles saved, 1 failed." {
		t.Fatalf("messages %q", messages)
	}
	if len(srv.Replies) != 4 || srv.Replies[1] != 1 || srv.Replies[0] != 0 {
		t.Fatalf("replies %v", srv.Replies)
	}
	if boxes := sess.TakeErrorBoxes(); len(boxes) != 1 || !boxes[0].IsError() {
		t.Fatalf("error boxes %+v", boxes)
	}
}

func TestDialogFailsTheJob(t *testing.T) {
	srv := sampleServer()
	sess := connect(t, srv)
	srv.Queue(guiservertest.Callback{Cmd: 206, Args: []uint32{6220, 0, 0}})
	err := sess.WaitJob(context.Background(), sess.Mark())
	if !errors.Is(err, guiserver.ErrDialog) {
		t.Fatalf("expected dialog error, got %v", err)
	}
}

func TestCancelJobStopsRunningSave(t *testing.T) {
	srv := sampleServer()
	srv.HoldSave = true
	sess := connect(t, srv)
	openAndWait(t, sess, "/x.iso")
	if err := sess.SaveAllSelectedTitlesToMkv(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := sess.WaitJob(ctx, sess.Mark()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected the held job to time out, got %v", err)
	}
	if !sess.InJob() {
		t.Fatal("expected job mode")
	}
	if err := sess.CancelJob(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	if !srv.Canceled || sess.InJob() {
		t.Fatal("expected canceled job")
	}
}

func TestCloseSignalsExit(t *testing.T) {
	srv := sampleServer()
	sess, err := srv.Connect()
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.Close(time.Second); err != nil {
		t.Fatal(err)
	}
	if !srv.Exited {
		t.Fatal("expected SignalExit")
	}
	if err := sess.OnIdle(); err == nil {
		t.Fatal("expected calls after close to fail")
	}
}

func TestServerVanishingBreaksTheSession(t *testing.T) {
	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()
	go func() {
		_, _ = serverW.Write([]byte("A0001:std$\xaa"))
		ack := make([]byte, 1)
		_, _ = io.ReadFull(serverR, ack)
		_, _ = io.ReadFull(serverR, ack) // first command
		_ = serverW.Close()
	}()
	client, err := guiserver.Connect(clientR, clientW, func() { _ = clientR.Close() })
	if err != nil {
		t.Fatal(err)
	}
	if err := client.OnIdle(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected unexpected EOF, got %v", err)
	}
	if err := client.OnIdle(); err == nil {
		t.Fatal("expected broken session to stay broken")
	}
}

func TestSilentServerTimesOut(t *testing.T) {
	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()
	go func() {
		_, _ = serverW.Write([]byte("A0001:std$\xaa"))
		_, _ = io.Copy(io.Discard, serverR)
	}()
	client, err := guiserver.Connect(clientR, clientW, func() { _ = clientR.CloseWithError(errors.New("killed")) })
	if err != nil {
		t.Fatal(err)
	}
	client.SetTimeout(50 * time.Millisecond)
	if err := client.OnIdle(); !errors.Is(err, guiserver.ErrTimeout) {
		t.Fatalf("expected timeout, got %v", err)
	}
}
