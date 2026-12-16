// Package tokens counts o200k_base tokens offline. The vocabulary file is
// OpenAI's o200k_base.tiktoken (MIT, from github.com/openai/tiktoken), gzipped
// and embedded so no network is needed.
package tokens

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"strconv"
	"sync"

	tiktoken "github.com/pkoukk/tiktoken-go"
)

//go:embed o200k_base.tiktoken.gz
var vocabGz []byte

// vocabSHA256 is the hash OpenAI publishes for o200k_base.tiktoken.
const vocabSHA256 = "446a9538cb6c348e3516120d7c08b09f57c36495e2acfffe59a5bf8b0cfb1a2d"

// Name is the encoding used for every token count.
const Name = "o200k_base"

var (
	once    sync.Once
	enc     *tiktoken.Tiktoken
	loadErr error
)

type loader struct{}

func (loader) LoadTiktokenBpe(string) (map[string]int, error) {
	zr, err := gzip.NewReader(bytes.NewReader(vocabGz))
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != vocabSHA256 {
		return nil, fmt.Errorf("embedded o200k_base vocabulary does not match OpenAI's hash")
	}
	ranks := make(map[string]int, 200000)
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		sp := bytes.IndexByte(line, ' ')
		if sp < 0 {
			return nil, fmt.Errorf("bad vocabulary line")
		}
		tok, err := base64.StdEncoding.DecodeString(string(line[:sp]))
		if err != nil {
			return nil, err
		}
		rank, err := strconv.Atoi(string(line[sp+1:]))
		if err != nil {
			return nil, err
		}
		ranks[string(tok)] = rank
	}
	return ranks, nil
}

func load() {
	tiktoken.SetBpeLoader(loader{})
	enc, loadErr = tiktoken.GetEncoding(Name)
}

// Ready loads the vocabulary and reports any error.
func Ready() error {
	once.Do(load)
	return loadErr
}

// Count returns the number of o200k_base tokens in s. Special-token text such
// as "<|endoftext|>" is counted as ordinary text.
func Count(s string) int {
	if s == "" {
		return 0
	}
	once.Do(load)
	if loadErr != nil {
		return approx(s)
	}
	return len(enc.EncodeOrdinary(s))
}

// approx is a fallback used only if the vocabulary failed to load.
func approx(s string) int { return (len(s) + 3) / 4 }
