package opml

import (
	"encoding/xml"
	"errors"
	"io"
	"sort"
	"strings"
)

const maxFolderDepth = 64

type Outline struct {
	Text     string    `xml:"text,attr"`
	Title    string    `xml:"title,attr,omitempty"`
	Type     string    `xml:"type,attr,omitempty"`
	XMLURL   string    `xml:"xmlUrl,attr,omitempty"`
	HTMLURL  string    `xml:"htmlUrl,attr,omitempty"`
	URL      string    `xml:"url,attr,omitempty"`
	Outlines []Outline `xml:"outline"`
}

type Tagged struct {
	Outline Outline
	Tags    []string
}

type Feed struct {
	FeedURL string
	Title   string
	SiteURL string
	Tags    []string
}

type document struct {
	XMLName xml.Name `xml:"opml"`
	Version string   `xml:"version,attr"`
	Title   string   `xml:"head>title"`
	Body    *body    `xml:"body"`
}

type body struct {
	Outlines []Outline `xml:"outline"`
}

func Encode(title string, outlines []Tagged, folders bool) (string, error) {
	doc := document{Version: "2.0", Title: title, Body: &body{}}
	byTag := map[string][]Outline{}
	for _, o := range outlines {
		if !folders || len(o.Tags) == 0 {
			doc.Body.Outlines = append(doc.Body.Outlines, o.Outline)
		}
		if folders {
			for _, tag := range o.Tags {
				byTag[tag] = append(byTag[tag], o.Outline)
			}
		}
	}
	names := make([]string, 0, len(byTag))
	for name := range byTag {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		doc.Body.Outlines = append(doc.Body.Outlines, Outline{Text: name, Outlines: byTag[name]})
	}
	encoded, err := xml.MarshalIndent(doc, "", "  ")
	return xml.Header + string(encoded) + "\n", err
}

func Parse(input string) ([]Feed, error) {
	d := xml.NewDecoder(strings.NewReader(input))
	var doc document
	if err := d.Decode(&doc); err != nil || doc.Body == nil {
		return nil, errors.New("Choose a valid OPML file with a body element")
	}
	if err := rejectTrailingContent(d); err != nil {
		return nil, err
	}
	var feeds []Feed
	var walk func([]Outline, []string, int) error
	walk = func(outlines []Outline, parents []string, depth int) error {
		if depth > maxFolderDepth {
			return errors.New("OPML folders are nested too deeply")
		}
		for _, o := range outlines {
			name := strings.TrimSpace(o.Text)
			if name == "" {
				name = strings.TrimSpace(o.Title)
			}
			path := append([]string(nil), parents...)
			if o.XMLURL != "" || strings.EqualFold(o.Type, "rss") || strings.EqualFold(o.Type, "atom") {
				feeds = append(feeds, Feed{FeedURL: o.XMLURL, Title: name, SiteURL: o.HTMLURL, Tags: path})
			} else if name != "" {
				path = append(path, name)
			}
			if err := walk(o.Outlines, path, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(doc.Body.Outlines, nil, 0); err != nil {
		return nil, err
	}
	return feeds, nil
}

func rejectTrailingContent(d *xml.Decoder) error {
	for {
		token, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return errors.New("Invalid OPML document")
		}
		if text, ok := token.(xml.CharData); ok && strings.TrimSpace(string(text)) == "" {
			continue
		}
		if _, ok := token.(xml.Comment); ok {
			continue
		}
		return errors.New("Unexpected content after the OPML document")
	}
}
