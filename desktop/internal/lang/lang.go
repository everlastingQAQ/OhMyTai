// Package lang is the language of what the program says: which one is in
// force, where the user's choice is kept, and a text in both. It holds no
// words of its own; every package keeps its own, and knows only this one.
package lang

import (
	"errors"
	"fmt"
	"strings"
)

// Lang is a language the program speaks. The zero value is Chinese, which is
// what it has always spoken.
type Lang uint8

const (
	ZH Lang = iota
	EN
)

func (l Lang) String() string {
	if l == EN {
		return "en"
	}
	return "zh"
}

// MarshalText writes "zh" or "en", as the status tells it.
func (l Lang) MarshalText() ([]byte, error) { return []byte(l.String()), nil }

func (l *Lang) UnmarshalText(b []byte) error {
	switch string(b) {
	case "zh":
		*l = ZH
	case "en":
		*l = EN
	default:
		return errors.New("lang: unknown language")
	}
	return nil
}

// Choice is what the user set.
type Choice string

const (
	System  Choice = "system" // as Windows shows itself
	Chinese Choice = "zh"
	English Choice = "en"
)

func (c Choice) Valid() bool { return c == System || c == Chinese || c == English }

// State is the choice and what it comes to.
type State struct {
	Choice   Choice `json:"choice"`
	Language Lang   `json:"language"`
}

// Resolve is the language in force. system is the display language of
// Windows, such as "zh-CN": any Chinese one gives Chinese, everything else
// English. Chinese also where the system would not tell.
func Resolve(c Choice, system string) Lang {
	switch c {
	case Chinese:
		return ZH
	case English:
		return EN
	}
	primary, _, _ := strings.Cut(strings.ToLower(system), "-")
	if primary == "" || primary == "zh" {
		return ZH
	}
	return EN
}

// Text is one thing the program says, in both languages. T takes both, so a
// text that leaves one out does not build.
type Text struct{ zh, en string }

// T is a text: the Chinese and the English of it.
func T(zh, en string) Text { return Text{zh, en} }

// In is the text in l.
func (t Text) In(l Lang) string {
	if l == EN {
		return t.en
	}
	return t.zh
}

// Format fills the text in l, whose two forms take the same values in the same
// order.
func (t Text) Format(l Lang, a ...any) string { return fmt.Sprintf(t.In(l), a...) }
