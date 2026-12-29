package content

import (
	"errors"
	"log"

	"github.com/chancelyg/memento/internal/httpx"
)

// AboutSlug addresses the page about the site. Its text is a site setting,
// not an article: the content source holds articles only.
const AboutSlug = "about"

// retired is the directory of standalone pages older releases published. Its
// files are still staged, so that a refresh can name what it leaves out and
// an earlier about page can be taken over.
const retired = "pages"

// About renders body as the about page last changed on date. It accepts the
// same Markdown as an article, without local images.
func About(body, date string) (*Article, error) {
	if !httpx.Date(date) {
		return nil, errors.New("日期应为 YYYY-MM-DD")
	}
	p := &Article{Title: "关于", Slug: AboutSlug, Kind: AboutSlug, Date: date, Body: body, Files: map[string]string{}}
	if err := p.render("", nil); err != nil {
		return nil, err
	}
	return p, nil
}

// SetAbout replaces the about page; nil removes it.
func (a *Service) SetAbout(p *Article) { a.about.Store(p) }

// About returns the about page, or nil without one.
func (a *Service) About() *Article { return a.about.Load() }

// Find returns the page shown at /p/<slug>, or nil.
func (a *Service) Find(slug string) *Article {
	if p := a.About(); p != nil && slug == AboutSlug {
		return p
	}
	return a.Current().BySlug[slug]
}

// RetiredAbout returns the about page an older release published from the
// content source, or nil. A protected page is never offered: the setting
// that takes it over is public.
func (a *Service) RetiredAbout() *Article {
	idx := a.Current()
	for _, file := range idx.Ignored {
		p, err := read(idx.Root, file, retired, nil)
		if err != nil || p == nil || p.Slug != AboutSlug {
			continue
		}
		if p.Password != "" {
			log.Printf("%s is password protected and was not taken over as the about page", file)
			return nil
		}
		return p
	}
	return nil
}
