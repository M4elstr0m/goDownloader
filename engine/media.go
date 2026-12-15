package engine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"godownloader/plugin"
	"godownloader/transfer"
)

const (
	MediaMuxed = "muxed"
	MediaAudio = "audio"
	MediaVideo = "video"
	MediaMerge = "merge"
)

var qualitySuffix = regexp.MustCompile(`\s\[[^\]]*\](\.\w+)$`)

func isMedia(l *Link) bool {
	return l.Kind == plugin.KindMuxed || l.Kind == plugin.KindVideo || l.Kind == plugin.KindAudio
}

func (e *Engine) SetFFmpeg(path string) {
	e.mu.Lock()
	e.ffmpeg = path
	e.mu.Unlock()
}

func (e *Engine) ffmpegPath() string {
	e.mu.Lock()
	p := e.ffmpeg
	e.mu.Unlock()
	if p != "" {
		return p
	}
	found, _ := exec.LookPath("ffmpeg")
	return found
}

func (e *Engine) HasFFmpeg() bool { return e.ffmpegPath() != "" }

// SetMediaMode picks, for every video among the given links, which of its streams are downloaded.
// Streams of a group are listed best first, so the first of each kind is the best one.
func (e *Engine) SetMediaMode(ids []int, mode string) (int, error) {
	if mode != MediaMuxed && mode != MediaAudio && mode != MediaVideo && mode != MediaMerge {
		return 0, fmt.Errorf("unknown media mode %q", mode)
	}
	if mode == MediaMerge && !e.HasFFmpeg() {
		return 0, fmt.Errorf("ffmpeg was not found: install it to merge video and audio")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	type key struct{ pkg, group string }
	chosen := map[int]bool{}
	for _, id := range ids {
		if l := e.find(id); l != nil {
			chosen[id] = true
		}
	}
	groups := map[key][]*Link{}
	var order []key
	for _, l := range e.links {
		if !chosen[l.ID] || !isMedia(l) {
			continue
		}
		k := key{l.Package, l.Group}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], l)
	}
	changed := 0
	for _, k := range order {
		first := map[string]*Link{}
		for _, l := range groups[k] {
			if first[l.Kind] == nil {
				first[l.Kind] = l
			}
		}
		want := map[*Link]bool{}
		merge := false
		switch mode {
		case MediaMuxed:
			if first[plugin.KindMuxed] == nil {
				continue
			}
			want[first[plugin.KindMuxed]] = true
		case MediaAudio:
			if first[plugin.KindAudio] == nil {
				continue
			}
			want[first[plugin.KindAudio]] = true
		case MediaVideo:
			if first[plugin.KindVideo] == nil {
				continue
			}
			want[first[plugin.KindVideo]] = true
		case MediaMerge:
			if first[plugin.KindVideo] == nil || first[plugin.KindAudio] == nil {
				continue
			}
			want[first[plugin.KindVideo]], want[first[plugin.KindAudio]] = true, true
			merge = true
		}
		for _, l := range groups[k] {
			if l.State == Finished || l.State == Downloading {
				continue
			}
			l.Disabled = !want[l]
			l.Merge = merge && want[l]
			changed++
			e.emitLocked(EventState, l)
		}
	}
	e.saveLocked()
	e.cond.Broadcast()
	return changed, nil
}

func mergedName(video string) string {
	return qualitySuffix.ReplaceAllString(video, "$1")
}

func (e *Engine) mergeGroup(id int) {
	e.mu.Lock()
	l := e.find(id)
	if l == nil || !l.Merge || l.State != Finished {
		e.mu.Unlock()
		return
	}
	var video, audio *Link
	for _, o := range e.links {
		if o.Package != l.Package || o.Group != l.Group || !o.Merge || o.Disabled {
			continue
		}
		if o.State != Finished {
			e.mu.Unlock()
			return
		}
		switch o.Kind {
		case plugin.KindVideo:
			video = o
		case plugin.KindAudio:
			audio = o
		}
	}
	if video == nil || audio == nil {
		e.mu.Unlock()
		return
	}
	video.Merge, audio.Merge = false, false
	videoDest, audioDest, videoName := video.Dest, audio.Dest, video.Name
	videoID, audioID := video.ID, audio.ID
	e.mu.Unlock()

	ext := ".mkv"
	if strings.EqualFold(filepath.Ext(videoDest), ".mp4") && strings.EqualFold(filepath.Ext(audioDest), ".m4a") {
		ext = ".mp4"
	}
	outName := strings.TrimSuffix(mergedName(videoName), filepath.Ext(videoName)) + ext
	out := filepath.Join(filepath.Dir(videoDest), outName)
	err := e.runFFmpeg(videoDest, audioDest, out)

	e.mu.Lock()
	defer e.mu.Unlock()
	v, a := e.find(videoID), e.find(audioID)
	if err != nil {
		e.logLocked("merge failed: %s: %v", videoName, err)
		for _, x := range []*Link{v, a} {
			if x != nil {
				x.Error = "merge failed: " + err.Error()
				e.emitLocked(EventState, x)
			}
		}
		e.saveLocked()
		return
	}
	os.Remove(videoDest)
	os.Remove(audioDest)
	if a != nil {
		e.removeLocked(audioID)
	}
	if v != nil {
		v.Name = outName
		v.Dest = out
		v.Kind = plugin.KindMuxed
		if fi, err := os.Stat(out); err == nil {
			v.Size, v.Done = fi.Size(), fi.Size()
		}
		e.logLocked("merged: %s", outName)
		e.emitLocked(EventState, v)
	}
	e.saveLocked()
}

func (e *Engine) runFFmpeg(video, audio, out string) error {
	bin := e.ffmpegPath()
	if bin == "" {
		return fmt.Errorf("ffmpeg was not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	tmp := transfer.PartPath(out)
	args := []string{"-y", "-v", "error", "-i", video, "-i", audio, "-map", "0:v:0", "-map", "1:a:0", "-c", "copy", "-f", map[bool]string{true: "mp4", false: "matroska"}[strings.EqualFold(filepath.Ext(out), ".mp4")], tmp}
	if b, err := exec.CommandContext(ctx, bin, args...).CombinedOutput(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(b)))
	}
	return os.Rename(tmp, out)
}

func (e *Engine) ffmpegLocked() bool {
	if e.ffmpeg != "" {
		return true
	}
	_, err := exec.LookPath("ffmpeg")
	return err == nil
}

// A video that arrives as separate picture and sound streams is merged by default when ffmpeg is there.
func (e *Engine) markDefaultMergesLocked(added []Link) {
	if !e.ffmpegLocked() {
		return
	}
	type key struct{ pkg, group string }
	video, audio := map[key]*Link{}, map[key]*Link{}
	for _, a := range added {
		l := e.find(a.ID)
		if l == nil || l.Group == "" || l.Disabled || l.State != Grabbed {
			continue
		}
		k := key{l.Package, l.Group}
		switch l.Kind {
		case plugin.KindVideo:
			if video[k] == nil {
				video[k] = l
			}
		case plugin.KindAudio:
			if audio[k] == nil {
				audio[k] = l
			}
		}
	}
	for k, v := range video {
		if a := audio[k]; a != nil {
			v.Merge, a.Merge = true, true
		}
	}
}

// SetMediaQuality picks, for every video among the links, the picture stream that fits the wish:
// "best", "worst", or a height such as "720" (the tallest stream that is not taller, else the smallest).
// Only kinds that are currently switched on change, so it works together with SetMediaMode.
func (e *Engine) SetMediaQuality(ids []int, quality string) (int, error) {
	limit := -1
	switch quality {
	case "best", "worst":
	default:
		n, err := strconv.Atoi(quality)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("unknown quality %q", quality)
		}
		limit = n
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	chosen := map[int]bool{}
	for _, id := range ids {
		chosen[id] = true
	}
	type key struct{ pkg, group, kind string }
	groups := map[key][]*Link{}
	var order []key
	merging := map[[2]string]bool{}
	for _, l := range e.links {
		if !chosen[l.ID] || (l.Kind != plugin.KindMuxed && l.Kind != plugin.KindVideo) {
			continue
		}
		k := key{l.Package, l.Group, l.Kind}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], l)
		if l.Merge {
			merging[[2]string{l.Package, l.Group}] = true
		}
	}
	changed := 0
	for _, k := range order {
		list := groups[k]
		on := false
		for _, l := range list {
			if !l.Disabled && l.State != Finished {
				on = true
			}
		}
		if !on {
			continue
		}
		var pick *Link
		for _, l := range list {
			if l.State == Finished || l.State == Downloading {
				continue
			}
			switch {
			case pick == nil:
				pick = l
			case quality == "worst":
				if l.Height < pick.Height {
					pick = l
				}
			case quality == "best":
				if l.Height > pick.Height {
					pick = l
				}
			default:
				fits, pickFits := l.Height <= limit, pick.Height <= limit
				if (fits && !pickFits) || (fits && pickFits && l.Height > pick.Height) || (!fits && !pickFits && l.Height < pick.Height) {
					pick = l
				}
			}
		}
		if pick == nil {
			continue
		}
		merge := merging[[2]string{k.pkg, k.group}] && k.kind == plugin.KindVideo
		for _, l := range list {
			if l.State == Finished || l.State == Downloading {
				continue
			}
			l.Disabled = l != pick
			l.Merge = merge && l == pick
			changed++
			e.emitLocked(EventState, l)
		}
	}
	e.saveLocked()
	e.cond.Broadcast()
	return changed, nil
}

// ChooseVariant switches on one stream of a video and switches off the other streams of the same kind of the same video:
// the picture variants (with sound or video only) are one family, the sound variants another.
func (e *Engine) ChooseVariant(id int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	l := e.find(id)
	if l == nil {
		return fmt.Errorf("no link %d", id)
	}
	if !isMedia(l) || l.State == Finished || l.State == Downloading {
		return fmt.Errorf("this entry has no other versions to choose from")
	}
	picture := l.Kind != plugin.KindAudio
	sameFamily := func(o *Link) bool {
		return o.Package == l.Package && o.Group == l.Group && isMedia(o) && (o.Kind != plugin.KindAudio) == picture
	}
	merging, soundOn := false, false
	for _, o := range e.links {
		if o.Package == l.Package && o.Group == l.Group && o.Merge {
			merging = true
		}
		if o.Package == l.Package && o.Group == l.Group && o.Kind == plugin.KindAudio && !o.Disabled {
			soundOn = true
		}
	}
	for _, o := range e.links {
		if !sameFamily(o) || o.State == Finished || o.State == Downloading {
			continue
		}
		o.Disabled = o != l
		o.Merge = false
		e.emitLocked(EventState, o)
	}
	if picture && l.Kind == plugin.KindVideo && soundOn && (merging || e.ffmpegLocked()) {
		for _, o := range e.links {
			if o.Package == l.Package && o.Group == l.Group && (o == l || (o.Kind == plugin.KindAudio && !o.Disabled)) {
				o.Merge = e.ffmpegLocked()
				e.emitLocked(EventState, o)
			}
		}
	}
	if picture && l.Kind == plugin.KindMuxed {
		for _, o := range e.links {
			if o.Package == l.Package && o.Group == l.Group && o.Kind == plugin.KindAudio && o.State != Finished && o.State != Downloading {
				o.Disabled, o.Merge = true, false
				e.emitLocked(EventState, o)
			}
		}
	}
	e.saveLocked()
	e.cond.Broadcast()
	return nil
}

// Once one version of a video is on its way (switched on and no longer in the Links tab), the versions that were
// switched off are removed, so the list holds only what was chosen.
func (e *Engine) pruneVariantsLocked() {
	type key struct {
		pkg, group string
		picture    bool
	}
	chosen := map[key]bool{}
	for _, l := range e.links {
		if isMedia(l) && l.Group != "" && !l.Disabled && l.State != Grabbed {
			chosen[key{l.Package, l.Group, l.Kind != plugin.KindAudio}] = true
		}
	}
	var drop []int
	for _, l := range e.links {
		if isMedia(l) && l.Group != "" && l.Disabled && chosen[key{l.Package, l.Group, l.Kind != plugin.KindAudio}] {
			drop = append(drop, l.ID)
		}
	}
	for _, id := range drop {
		e.removeLocked(id)
	}
}
