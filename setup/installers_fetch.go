// Downloading an ISO: resumable, hashed while it streams, and only renamed into place once
// its SHA-256 matches.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"
)

// download fetches url into dest, resuming dest.part when it is there, and checks the
// whole file against want (lower-case hex SHA-256). On a mismatch the partial file is
// deleted, so the next try starts clean.
func download(c *http.Client, url, dest, want string, progress io.Writer) error {
	part := dest + ".part"
	h := sha256.New()
	var have int64
	if f, err := os.Open(part); err == nil {
		n, err := io.Copy(h, f)
		f.Close()
		if err != nil {
			return err
		}
		have = n
	}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "pocketagent-setup/"+version)
	if have > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(have, 10)+"-")
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	flags := os.O_CREATE | os.O_WRONLY
	switch {
	case have > 0 && resp.StatusCode == http.StatusPartialContent:
		flags |= os.O_APPEND
	case resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && have > 0:
		// The partial file is already whole (or longer than the file): check it as it is.
		resp.Body.Close()
		return finish(part, dest, hex.EncodeToString(h.Sum(nil)), want)
	case resp.StatusCode == http.StatusOK:
		flags |= os.O_TRUNC // no resume from this server: start over
		h.Reset()
		have = 0
	default:
		return fmt.Errorf("%s: %s", url, resp.Status)
	}
	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return err
	}
	total := int64(-1)
	if resp.ContentLength >= 0 {
		total = have + resp.ContentLength
	}
	w := &progressWriter{out: progress, done: have, total: total}
	_, err = io.Copy(io.MultiWriter(f, h, w), resp.Body)
	w.end()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("the download stopped (run the same command again to resume): %w", err)
	}
	return finish(part, dest, hex.EncodeToString(h.Sum(nil)), want)
}

func finish(part, dest, got, want string) error {
	if got != want {
		os.Remove(part)
		return fmt.Errorf("the SHA-256 of the download is %s, the project publishes %s: deleted it. Try again; if it happens again, do not use this download", got, want)
	}
	return os.Rename(part, dest)
}

// verifyFile checks a file on disk against a SHA-256.
func verifyFile(path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	got, err := sha256Of(f)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("the SHA-256 of %s is %s, expected %s", path, got, want)
	}
	return nil
}

// progressWriter prints how far a download is, at most twice a second.
type progressWriter struct {
	out         io.Writer
	done, total int64
	last        time.Time
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	if p.out != nil && time.Since(p.last) > 500*time.Millisecond {
		p.last = time.Now()
		if p.total > 0 {
			fmt.Fprintf(p.out, "\r  %s of %s (%d%%)   ", human(p.done), human(p.total), p.done*100/p.total)
		} else {
			fmt.Fprintf(p.out, "\r  %s   ", human(p.done))
		}
	}
	return len(b), nil
}

func (p *progressWriter) end() {
	if p.out != nil {
		fmt.Fprintf(p.out, "\r  %s                          \n", human(p.done))
	}
}

var errNoPerson = errors.New("this needs a person at a terminal")
