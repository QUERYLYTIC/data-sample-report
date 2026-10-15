package analyze

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

// mediaInfo is what we learn about an audio or video file.
type mediaInfo struct {
	duration   float64
	container  string
	audioCodec string
	videoCodec string
	sampleRate int
	channels   int
	bits       int
	bitrate    int
	width      int
	height     int
	fps        float64
}

func analyzeMedia(f *model.File, tools Tools) error {
	var mi mediaInfo
	var err error
	if tools.FFprobe != "" {
		mi, err = ffprobe(tools.FFprobe, f.Abs)
	}
	if tools.FFprobe == "" || err != nil || mi.duration <= 0 {
		native, nerr := nativeMedia(f)
		if nerr == nil && native.duration > 0 {
			mi, err = native, nil
		} else if err == nil {
			err = nerr
		}
	}
	if mi.duration <= 0 {
		asFiles(f)
		if err != nil {
			f.SetDetail("duration_unknown", err.Error())
		} else {
			f.SetDetail("duration_unknown", "format not read without ffprobe")
		}
		return nil
	}
	f.Unit = model.Seconds
	f.Units = math.Round(mi.duration*1000) / 1000
	f.SetDetail("duration_seconds", f.Units)
	set := func(k string, v any, ok bool) {
		if ok {
			f.SetDetail(k, v)
		}
	}
	set("container", mi.container, mi.container != "")
	set("audio_codec", mi.audioCodec, mi.audioCodec != "")
	set("video_codec", mi.videoCodec, mi.videoCodec != "")
	set("sample_rate", mi.sampleRate, mi.sampleRate > 0)
	set("channels", mi.channels, mi.channels > 0)
	set("bits_per_sample", mi.bits, mi.bits > 0)
	set("bitrate", mi.bitrate, mi.bitrate > 0)
	set("width", mi.width, mi.width > 0)
	set("height", mi.height, mi.height > 0)
	set("frame_rate", math.Round(mi.fps*100)/100, mi.fps > 0)
	// WAV is cut by the tool itself; everything else needs ffmpeg.
	f.Cuttable = tools.FFmpeg != "" || (f.Subtype == "WAV" && strings.HasPrefix(mi.audioCodec, "pcm"))
	return nil
}

func ffprobe(bin, path string) (mediaInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "-v", "error", "-print_format", "json", "-show_format", "-show_streams", "--", path).Output()
	if err != nil {
		return mediaInfo{}, err
	}
	var p struct {
		Format struct {
			Duration   string `json:"duration"`
			FormatName string `json:"format_name"`
			BitRate    string `json:"bit_rate"`
		} `json:"format"`
		Streams []struct {
			CodecType     string `json:"codec_type"`
			CodecName     string `json:"codec_name"`
			Width         int    `json:"width"`
			Height        int    `json:"height"`
			AvgFrameRate  string `json:"avg_frame_rate"`
			SampleRate    string `json:"sample_rate"`
			Channels      int    `json:"channels"`
			BitsPerSample int    `json:"bits_per_raw_sample,string"`
			Disposition   struct {
				AttachedPic int `json:"attached_pic"`
			} `json:"disposition"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &p); err != nil {
		return mediaInfo{}, err
	}
	mi := mediaInfo{container: p.Format.FormatName}
	mi.duration, _ = strconv.ParseFloat(p.Format.Duration, 64)
	mi.bitrate, _ = strconv.Atoi(p.Format.BitRate)
	for _, s := range p.Streams {
		switch s.CodecType {
		case "video":
			if s.Disposition.AttachedPic == 1 || mi.videoCodec != "" {
				continue
			}
			mi.videoCodec, mi.width, mi.height = s.CodecName, s.Width, s.Height
			mi.fps = parseRate(s.AvgFrameRate)
		case "audio":
			if mi.audioCodec != "" {
				continue
			}
			mi.audioCodec, mi.channels = s.CodecName, s.Channels
			mi.sampleRate, _ = strconv.Atoi(s.SampleRate)
			mi.bits = s.BitsPerSample
		}
	}
	return mi, nil
}

func parseRate(s string) float64 {
	a, b, ok := strings.Cut(s, "/")
	n, _ := strconv.ParseFloat(a, 64)
	if !ok {
		return n
	}
	d, _ := strconv.ParseFloat(b, 64)
	if d == 0 {
		return 0
	}
	return n / d
}

var errUnknownMedia = errors.New("format not read without ffprobe")

func nativeMedia(f *model.File) (mediaInfo, error) {
	fh, err := os.Open(f.Abs)
	if err != nil {
		return mediaInfo{}, err
	}
	defer fh.Close()
	head := make([]byte, 64)
	n, _ := io.ReadFull(fh, head)
	head = head[:n]
	switch {
	case len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WAVE":
		w, err := ReadWAV(fh)
		if err != nil {
			return mediaInfo{}, err
		}
		codec := "pcm"
		if w.Format != 1 && w.Format != 0xfffe && w.Format != 3 {
			codec = "wav format " + strconv.Itoa(int(w.Format))
		}
		return mediaInfo{container: "wav", audioCodec: codec, duration: w.Duration(), sampleRate: int(w.SampleRate), channels: int(w.Channels), bits: int(w.Bits)}, nil
	case len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "AVI ":
		return aviInfo(fh)
	case bytes.HasPrefix(head, []byte("fLaC")):
		return flacInfo(fh)
	case bytes.HasPrefix(head, []byte("OggS")):
		return oggInfo(fh, f.Size)
	case bytes.HasPrefix(head, []byte{0x1a, 0x45, 0xdf, 0xa3}):
		return mkvInfo(fh)
	case len(head) >= 8 && (string(head[4:8]) == "ftyp" || string(head[4:8]) == "moov" || string(head[4:8]) == "mdat" || string(head[4:8]) == "wide" || string(head[4:8]) == "free"):
		return mp4Info(fh, f.Size)
	case bytes.HasPrefix(head, []byte("ID3")) || (len(head) > 1 && head[0] == 0xff && head[1]&0xe0 == 0xe0):
		return mp3Info(fh, f.Size)
	}
	return mediaInfo{}, errUnknownMedia
}

// WAV describes a RIFF/WAVE file's format and where its samples are.
type WAV struct {
	Format     uint16
	Channels   uint16
	SampleRate uint32
	ByteRate   uint32
	BlockAlign uint16
	Bits       uint16
	DataOffset int64
	DataSize   int64
	FmtChunk   []byte
}

// Duration is the playing time in seconds.
func (w WAV) Duration() float64 {
	if w.ByteRate == 0 {
		return 0
	}
	return float64(w.DataSize) / float64(w.ByteRate)
}

// ReadWAV reads the chunk list of a WAV file.
func ReadWAV(r io.ReadSeeker) (WAV, error) {
	var w WAV
	if _, err := r.Seek(12, io.SeekStart); err != nil {
		return w, err
	}
	pos := int64(12)
	var hdr [8]byte
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			break
		}
		id := string(hdr[:4])
		size := int64(binary.LittleEndian.Uint32(hdr[4:]))
		pos += 8
		switch id {
		case "fmt ":
			b := make([]byte, size)
			if _, err := io.ReadFull(r, b); err != nil || len(b) < 16 {
				return w, errors.New("bad WAV fmt chunk")
			}
			w.FmtChunk = b
			w.Format = binary.LittleEndian.Uint16(b[0:])
			w.Channels = binary.LittleEndian.Uint16(b[2:])
			w.SampleRate = binary.LittleEndian.Uint32(b[4:])
			w.ByteRate = binary.LittleEndian.Uint32(b[8:])
			w.BlockAlign = binary.LittleEndian.Uint16(b[12:])
			w.Bits = binary.LittleEndian.Uint16(b[14:])
			pos += size
			if size%2 == 1 {
				r.Seek(1, io.SeekCurrent)
				pos++
			}
		case "data":
			w.DataOffset, w.DataSize = pos, size
			if w.FmtChunk != nil {
				return w, nil
			}
			pos += size + size%2
			if _, err := r.Seek(pos, io.SeekStart); err != nil {
				return w, err
			}
		default:
			pos += size + size%2
			if _, err := r.Seek(pos, io.SeekStart); err != nil {
				return w, err
			}
		}
	}
	if w.FmtChunk == nil || w.DataOffset == 0 {
		return w, errors.New("WAV without fmt or data chunk")
	}
	return w, nil
}

func aviInfo(r io.ReadSeeker) (mediaInfo, error) {
	buf := make([]byte, 4096)
	r.Seek(0, io.SeekStart)
	n, _ := io.ReadFull(r, buf)
	buf = buf[:n]
	i := bytes.Index(buf, []byte("avih"))
	if i < 0 || i+48 > len(buf) {
		return mediaInfo{}, errors.New("no AVI header")
	}
	h := buf[i+8:]
	usPerFrame := binary.LittleEndian.Uint32(h[0:])
	frames := binary.LittleEndian.Uint32(h[16:])
	mi := mediaInfo{container: "avi", width: int(binary.LittleEndian.Uint32(h[32:])), height: int(binary.LittleEndian.Uint32(h[36:]))}
	mi.duration = float64(usPerFrame) * float64(frames) / 1e6
	if usPerFrame > 0 {
		mi.fps = 1e6 / float64(usPerFrame)
	}
	if j := bytes.Index(buf, []byte("vids")); j >= 0 && j+8 <= len(buf) {
		mi.videoCodec = strings.TrimRight(string(buf[j+4:j+8]), "\x00 ")
	}
	return mi, nil
}

func flacInfo(r io.ReadSeeker) (mediaInfo, error) {
	r.Seek(4, io.SeekStart)
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil || hdr[0]&0x7f != 0 {
		return mediaInfo{}, errors.New("no FLAC STREAMINFO")
	}
	si := make([]byte, 34)
	if _, err := io.ReadFull(r, si); err != nil {
		return mediaInfo{}, err
	}
	v := binary.BigEndian.Uint64(si[10:18])
	rate := int(v >> 44)
	ch := int((v>>41)&0x7) + 1
	bits := int((v>>36)&0x1f) + 1
	total := v & 0xfffffffff
	mi := mediaInfo{container: "flac", audioCodec: "flac", sampleRate: rate, channels: ch, bits: bits}
	if rate > 0 {
		mi.duration = float64(total) / float64(rate)
	}
	return mi, nil
}

func oggInfo(r io.ReadSeeker, size int64) (mediaInfo, error) {
	r.Seek(0, io.SeekStart)
	first := make([]byte, 512)
	n, _ := io.ReadFull(r, first)
	first = first[:n]
	mi := mediaInfo{container: "ogg"}
	preSkip := 0
	switch {
	case bytes.Contains(first, []byte("OpusHead")):
		i := bytes.Index(first, []byte("OpusHead"))
		mi.audioCodec, mi.sampleRate = "opus", 48000
		if i+12 <= len(first) {
			mi.channels = int(first[i+9])
			preSkip = int(binary.LittleEndian.Uint16(first[i+10:]))
		}
	case bytes.Contains(first, []byte("\x01vorbis")):
		i := bytes.Index(first, []byte("\x01vorbis"))
		mi.audioCodec = "vorbis"
		if i+16 <= len(first) {
			mi.channels = int(first[i+11])
			mi.sampleRate = int(binary.LittleEndian.Uint32(first[i+12:]))
		}
	case bytes.Contains(first, []byte("\x7fFLAC")):
		mi.audioCodec = "flac"
		if i := bytes.Index(first, []byte("fLaC")); i >= 0 && i+4+4+18 <= len(first) {
			v := binary.BigEndian.Uint64(first[i+8+10 : i+8+18])
			mi.sampleRate = int(v >> 44)
			mi.channels = int((v>>41)&0x7) + 1
		}
	default:
		return mediaInfo{}, errUnknownMedia
	}
	tail := int64(65536)
	if tail > size {
		tail = size
	}
	r.Seek(size-tail, io.SeekStart)
	buf := make([]byte, tail)
	n, _ = io.ReadFull(r, buf)
	buf = buf[:n]
	i := bytes.LastIndex(buf, []byte("OggS"))
	if i < 0 || i+14 > len(buf) || mi.sampleRate == 0 {
		return mi, errors.New("no final Ogg page")
	}
	granule := int64(binary.LittleEndian.Uint64(buf[i+6:]))
	mi.duration = float64(granule-int64(preSkip)) / float64(mi.sampleRate)
	return mi, nil
}

func mp3Info(r io.ReadSeeker, size int64) (mediaInfo, error) {
	r.Seek(0, io.SeekStart)
	var hdr [10]byte
	io.ReadFull(r, hdr[:])
	start := int64(0)
	if bytes.HasPrefix(hdr[:], []byte("ID3")) {
		start = 10 + int64(hdr[6]&0x7f)<<21 | int64(hdr[7]&0x7f)<<14 | int64(hdr[8]&0x7f)<<7 | int64(hdr[9]&0x7f)
	}
	r.Seek(start, io.SeekStart)
	buf := make([]byte, 16384)
	n, _ := io.ReadFull(r, buf)
	buf = buf[:n]
	for i := 0; i+4 <= len(buf); i++ {
		if buf[i] != 0xff || buf[i+1]&0xe0 != 0xe0 {
			continue
		}
		h := binary.BigEndian.Uint32(buf[i:])
		ver := (h >> 19) & 3   // 3 = MPEG1, 2 = MPEG2, 0 = MPEG2.5
		layer := (h >> 17) & 3 // 1 = layer III
		bri := (h >> 12) & 0xf
		sri := (h >> 10) & 3
		if ver == 1 || layer != 1 || bri == 0 || bri == 15 || sri == 3 {
			continue
		}
		rates := map[uint32][3]int{3: {44100, 48000, 32000}, 2: {22050, 24000, 16000}, 0: {11025, 12000, 8000}}
		v1 := []int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
		v2 := []int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}
		rate := rates[ver][sri]
		kbps := v2[bri]
		spf := 576
		if ver == 3 {
			kbps, spf = v1[bri], 1152
		}
		ch := 2
		if (h>>6)&3 == 3 {
			ch = 1
		}
		mi := mediaInfo{container: "mp3", audioCodec: "mp3", sampleRate: rate, channels: ch, bitrate: kbps * 1000}
		// A Xing/Info or VBRI header gives the exact frame count.
		frame := buf[i:]
		if j := bytes.Index(frame[:min(len(frame), 200)], []byte("Xing")); j < 0 {
			j = bytes.Index(frame[:min(len(frame), 200)], []byte("Info"))
			if j >= 0 {
				return xingDuration(mi, frame[j:], spf, rate, size-start)
			}
		} else {
			return xingDuration(mi, frame[j:], spf, rate, size-start)
		}
		if j := bytes.Index(frame[:min(len(frame), 200)], []byte("VBRI")); j >= 0 && j+18 <= len(frame) {
			frames := binary.BigEndian.Uint32(frame[j+14:])
			mi.duration = float64(frames) * float64(spf) / float64(rate)
			return mi, nil
		}
		mi.duration = float64(size-start) * 8 / float64(kbps*1000)
		return mi, nil
	}
	return mediaInfo{}, errors.New("no MP3 frame found")
}

func xingDuration(mi mediaInfo, x []byte, spf, rate int, audioBytes int64) (mediaInfo, error) {
	if len(x) >= 12 && binary.BigEndian.Uint32(x[4:])&1 == 1 {
		frames := binary.BigEndian.Uint32(x[8:])
		mi.duration = float64(frames) * float64(spf) / float64(rate)
		if mi.duration > 0 {
			mi.bitrate = int(float64(audioBytes) * 8 / mi.duration)
		}
		return mi, nil
	}
	mi.duration = float64(audioBytes) * 8 / float64(mi.bitrate)
	return mi, nil
}

// mp4Info walks the box tree of MP4, MOV and M4A files.
func mp4Info(r io.ReadSeeker, size int64) (mediaInfo, error) {
	mi := mediaInfo{container: "mp4"}
	var moov []byte
	pos := int64(0)
	for pos+8 <= size {
		r.Seek(pos, io.SeekStart)
		var h [16]byte
		if _, err := io.ReadFull(r, h[:8]); err != nil {
			break
		}
		bsize := int64(binary.BigEndian.Uint32(h[:4]))
		typ := string(h[4:8])
		hdr := int64(8)
		if bsize == 1 {
			io.ReadFull(r, h[8:16])
			bsize = int64(binary.BigEndian.Uint64(h[8:16]))
			hdr = 16
		} else if bsize == 0 {
			bsize = size - pos
		}
		if bsize < hdr {
			break
		}
		if typ == "ftyp" {
			b := make([]byte, 4)
			io.ReadFull(r, b)
			if strings.HasPrefix(string(b), "qt") {
				mi.container = "mov"
			}
		}
		if typ == "moov" {
			if bsize > 256<<20 {
				return mi, errors.New("moov box too large")
			}
			moov = make([]byte, bsize-hdr)
			if _, err := io.ReadFull(r, moov); err != nil {
				return mi, err
			}
			break
		}
		pos += bsize
	}
	if moov == nil {
		return mi, errors.New("no moov box")
	}
	eachBox(moov, func(typ string, body []byte) {
		switch typ {
		case "mvhd":
			if len(body) >= 32 && body[0] == 1 {
				ts := binary.BigEndian.Uint32(body[20:])
				d := binary.BigEndian.Uint64(body[24:])
				if ts > 0 {
					mi.duration = float64(d) / float64(ts)
				}
			} else if len(body) >= 20 {
				ts := binary.BigEndian.Uint32(body[12:])
				d := binary.BigEndian.Uint32(body[16:])
				if ts > 0 {
					mi.duration = float64(d) / float64(ts)
				}
			}
		case "trak":
			var handler, codec string
			var w, h int
			var rate int
			walkBoxes(body, func(t string, b []byte) {
				switch t {
				case "tkhd":
					off := 76
					if len(b) > 0 && b[0] == 1 {
						off = 88
					}
					if len(b) >= off+8 {
						w = int(binary.BigEndian.Uint32(b[off:]) >> 16)
						h = int(binary.BigEndian.Uint32(b[off+4:]) >> 16)
					}
				case "hdlr":
					if len(b) >= 12 {
						handler = string(b[8:12])
					}
				case "stsd":
					if len(b) >= 16 {
						codec = strings.TrimSpace(string(b[12:16]))
						if len(b) >= 16+28+4 {
							rate = int(binary.BigEndian.Uint32(b[16+24:]) >> 16)
						}
					}
				}
			})
			switch handler {
			case "vide":
				if mi.videoCodec == "" {
					mi.videoCodec, mi.width, mi.height = codec, w, h
				}
			case "soun":
				if mi.audioCodec == "" {
					mi.audioCodec, mi.sampleRate = codec, rate
				}
			}
		}
	})
	return mi, nil
}

// eachBox calls fn for each direct child box.
func eachBox(b []byte, fn func(typ string, body []byte)) {
	for len(b) >= 8 {
		size := int(binary.BigEndian.Uint32(b[:4]))
		typ := string(b[4:8])
		hdr := 8
		if size == 1 && len(b) >= 16 {
			size = int(binary.BigEndian.Uint64(b[8:16]))
			hdr = 16
		} else if size == 0 {
			size = len(b)
		}
		if size < hdr || size > len(b) {
			return
		}
		fn(typ, b[hdr:size])
		b = b[size:]
	}
}

var containers = map[string]bool{"trak": true, "mdia": true, "minf": true, "stbl": true, "edts": true, "dinf": true}

// walkBoxes visits boxes recursively through the usual container boxes.
func walkBoxes(b []byte, fn func(typ string, body []byte)) {
	eachBox(b, func(t string, body []byte) {
		fn(t, body)
		if containers[t] {
			walkBoxes(body, fn)
		}
	})
}

// mkvInfo reads the Info and Tracks elements of Matroska and WebM files.
func mkvInfo(r io.ReadSeeker) (mediaInfo, error) {
	r.Seek(0, io.SeekStart)
	buf := make([]byte, 4<<20)
	n, _ := io.ReadFull(r, buf)
	buf = buf[:n]
	mi := mediaInfo{container: "matroska"}
	if bytes.Contains(buf[:min(len(buf), 64)], []byte("webm")) {
		mi.container = "webm"
	}
	scale := 1000000.0
	var dur float64
	var parse func(b []byte, depth int)
	parse = func(b []byte, depth int) {
		for len(b) > 0 && depth < 6 {
			id, il := ebmlID(b)
			if il == 0 {
				return
			}
			size, sl := ebmlSize(b[il:])
			if sl == 0 {
				return
			}
			start := il + sl
			end := start + int(size)
			if size < 0 || end > len(b) {
				end = len(b) // unknown or cut-off size: parse what we have
			}
			body := b[start:end]
			switch id {
			case 0x18538067, 0x1549a966, 0x1654ae6b: // Segment, Info, Tracks
				parse(body, depth+1)
			case 0xae: // TrackEntry
				var kind uint64
				var codec string
				var w, h int
				var rate float64
				var ch int
				var walk func(bb []byte)
				walk = func(bb []byte) {
					for len(bb) > 0 {
						id2, l1 := ebmlID(bb)
						s2, l2 := ebmlSize(bb[l1:])
						if l1 == 0 || l2 == 0 || l1+l2+int(s2) > len(bb) || s2 < 0 {
							return
						}
						v := bb[l1+l2 : l1+l2+int(s2)]
						switch id2 {
						case 0x83:
							kind = ebmlUint(v)
						case 0x86:
							codec = string(v)
						case 0xe0, 0xe1: // Video, Audio
							walk(v)
						case 0xb0:
							w = int(ebmlUint(v))
						case 0xba:
							h = int(ebmlUint(v))
						case 0xb5:
							rate = ebmlFloat(v)
						case 0x9f:
							ch = int(ebmlUint(v))
						}
						bb = bb[l1+l2+int(s2):]
					}
				}
				walk(body)
				switch kind {
				case 1:
					if mi.videoCodec == "" {
						mi.videoCodec, mi.width, mi.height = codec, w, h
					}
				case 2:
					if mi.audioCodec == "" {
						mi.audioCodec, mi.sampleRate, mi.channels = codec, int(rate), ch
					}
				}
			case 0x2ad7b1:
				scale = float64(ebmlUint(body))
			case 0x4489:
				dur = ebmlFloat(body)
			case 0x1f43b675: // Cluster: media data starts, stop
				return
			}
			b = b[end:]
		}
	}
	// Skip the EBML header element.
	id, il := ebmlID(buf)
	if id != 0x1a45dfa3 {
		return mi, errors.New("not EBML")
	}
	size, sl := ebmlSize(buf[il:])
	if sl == 0 || il+sl+int(size) > len(buf) {
		return mi, errors.New("bad EBML header")
	}
	parse(buf[il+sl+int(size):], 0)
	mi.duration = dur * scale / 1e9
	if mi.duration <= 0 {
		return mi, errors.New("no duration in file header")
	}
	return mi, nil
}

func ebmlID(b []byte) (uint64, int) {
	if len(b) == 0 {
		return 0, 0
	}
	l := 0
	for i := 0; i < 4; i++ {
		if b[0]&(0x80>>i) != 0 {
			l = i + 1
			break
		}
	}
	if l == 0 || len(b) < l {
		return 0, 0
	}
	var v uint64
	for i := 0; i < l; i++ {
		v = v<<8 | uint64(b[i])
	}
	return v, l
}

// ebmlSize decodes a variable-length size; -1 means unknown size.
func ebmlSize(b []byte) (int64, int) {
	if len(b) == 0 {
		return 0, 0
	}
	l := 0
	for i := 0; i < 8; i++ {
		if b[0]&(0x80>>i) != 0 {
			l = i + 1
			break
		}
	}
	if l == 0 || len(b) < l {
		return 0, 0
	}
	v := uint64(b[0] & (0xff >> l))
	allOnes := v == uint64(0xff>>l)
	for i := 1; i < l; i++ {
		v = v<<8 | uint64(b[i])
		if b[i] != 0xff {
			allOnes = false
		}
	}
	if allOnes {
		return -1, l
	}
	return int64(v), l
}

func ebmlUint(b []byte) uint64 {
	var v uint64
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	return v
}

func ebmlFloat(b []byte) float64 {
	switch len(b) {
	case 4:
		return float64(math.Float32frombits(binary.BigEndian.Uint32(b)))
	case 8:
		return math.Float64frombits(binary.BigEndian.Uint64(b))
	}
	return 0
}
