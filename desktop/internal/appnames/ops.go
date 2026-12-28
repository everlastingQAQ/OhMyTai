package appnames

import "slices"

// Index answers who a key belongs to.
type Index struct {
	doc    Doc
	head   map[string]string // of merged names only
	merged map[string]int    // of heads only, into doc.Merges
}

// Index of d, which must not be changed while it is used.
func (d Doc) Index() Index {
	x := Index{doc: d, head: map[string]string{}, merged: map[string]int{}}
	for i, m := range d.Merges {
		x.merged[m.Head] = i
		for _, key := range m.Names {
			x.head[key] = m.Head
		}
	}
	return x
}

// Head is the key of the app a name is part of; its own when it is in none.
func (x Index) Head(key string) string {
	if head, ok := x.head[key]; ok {
		return head
	}
	return key
}

// Merged are the other names of the app whose key is head.
func (x Index) Merged(head string) []string {
	if i, ok := x.merged[head]; ok {
		return x.doc.Merges[i].Names
	}
	return nil
}

// Category is what the file says of the app whose key is head and which has no
// row in the settings; empty when it says nothing, and the records' own holds.
func (x Index) Category(head string) string {
	if i, ok := x.merged[head]; ok && x.doc.Merges[i].Category != "" {
		return x.doc.Merges[i].Category
	}
	return x.doc.Names[head]
}

// Categorize puts apps without a row into a category. That of a merged one is
// the merge's, so that taking it apart leaves every name as it was.
func (d Doc) Categorize(keys []string, category string) Doc {
	c := d.Clone()
	x := c.Index()
	for _, key := range keys {
		key = x.Head(key)
		if i, ok := x.merged[key]; ok {
			c.Merges[i].Category = category
		} else {
			c.Names[key] = category
		}
	}
	return c
}

// Join makes names parts of the app head. A name that is itself the head of a
// merge brings its names along, and that merge is kept for Split to give back.
// Only whole apps are merged: a part of another app is neither taken out of it
// nor made the head, unless all of that app comes along. category is the app's
// when head has no row, and empty when it has one.
func (d Doc) Join(head string, names []string, category string) (Doc, error) {
	c := d.Clone()
	x := c.Index()
	// whole: the app a key is part of is the head's own, or comes along.
	whole := func(key string) bool {
		owner := x.Head(key)
		return owner == key || owner == head || slices.Contains(names, owner)
	}
	if len(names) == 0 || !whole(head) {
		return Doc{}, ErrInvalid
	}
	add := map[string]bool{}
	for _, name := range names {
		if name == head || !whole(name) {
			return Doc{}, ErrInvalid
		}
		add[name] = true
		for _, other := range x.Merged(name) {
			add[other] = true
		}
	}
	delete(add, head) // the head was part of one of them
	for _, key := range x.Merged(head) {
		add[key] = true
	}
	out := Merge{Head: head, Category: category}
	for key := range add {
		out.Names = append(out.Names, key)
	}
	kept := []Merge{}
	for _, m := range c.Merges {
		switch {
		case m.Head == head:
			// Names added to an app all come apart again; what it had taken in
			// before is still to be given back.
			out.Was = append(out.Was, m.Was...)
		case add[m.Head] || slices.Contains(names, m.Head):
			out.Was = append(out.Was, m)
		default:
			kept = append(kept, m)
		}
	}
	c.Merges = append(kept, out)
	c.sort()
	if !c.valid() {
		return Doc{}, ErrFull
	}
	return c, nil
}

// SameGroups: the same names are the same apps in both.
func (d Doc) SameGroups(o Doc) bool {
	return slices.EqualFunc(d.Merges, o.Merges, func(a, b Merge) bool { return a.Head == b.Head && slices.Equal(a.Names, b.Names) })
}

// Earlier are the merges that Split would give back.
func (x Index) Earlier(head string) []Merge {
	if i, ok := x.merged[head]; ok {
		return x.doc.Merges[i].Was
	}
	return nil
}

// Split takes the app head apart again. The apps it had taken in are merged as
// they were, in the category they had; every other name is by itself. Nothing
// else changes.
func (d Doc) Split(head string) (Doc, error) {
	c := d.Clone()
	i, ok := c.Index().merged[head]
	if !ok {
		return Doc{}, ErrInvalid
	}
	was := c.Merges[i].Was
	c.Merges = append(slices.Delete(c.Merges, i, i+1), was...)
	c.sort()
	if !c.valid() {
		return Doc{}, ErrInvalid
	}
	return c, nil
}
