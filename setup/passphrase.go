package main

import (
	"crypto/rand"
	_ "embed"
	"errors"
	"math/big"
	"strings"
	"unicode"
)

// The EFF long word list (7776 words, about 12.9 bits each), CC BY 3.0 US,
// https://www.eff.org/dice. Six words: about 77 bits.
//
//go:embed eff_large_wordlist.txt
var wordlistText string

const passphraseWords = 6

func wordlist() []string { return strings.Fields(wordlistText) }

// NewPassphrase picks six random words with crypto/rand.
func NewPassphrase() (string, error) {
	words := wordlist()
	if len(words) != 7776 {
		return "", errors.New("the word list is damaged")
	}
	picked := make([]string, passphraseWords)
	for i := range picked {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(words))))
		if err != nil {
			return "", err
		}
		picked[i] = words[n.Int64()]
	}
	return strings.Join(picked, " "), nil
}

// normalizePassphrase forgives what people do when they type a passphrase back: extra
// spaces at the ends or between words. Nothing else is changed.
func normalizePassphrase(p string) string { return strings.Join(strings.Fields(p), " ") }

// CheckOwnPassphrase is the strength check for a passphrase you choose yourself: five
// words or more and 25 characters or more. A rough floor, not an estimate: the generated
// six words are the advice.
func CheckOwnPassphrase(p string) error {
	words := strings.FieldsFunc(p, func(r rune) bool { return unicode.IsSpace(r) || r == '-' })
	if len(words) < 5 || len([]rune(p)) < 25 {
		return errors.New("too weak: use five or more words and 25 or more characters, or let the tool pick six words")
	}
	return nil
}
