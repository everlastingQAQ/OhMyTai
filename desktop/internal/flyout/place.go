package flyout

// Screen is the monitor the icon is on: all of it, and what the taskbar leaves
// free. With a taskbar that hides itself the two are the same.
type Screen struct{ All, Work Rect }

// Place returns where the top left corner of a panel of w×h goes: beside the
// taskbar's side, level with the icon, gap away from what it keeps clear of,
// and wholly on the screen.
func Place(c Click, s Screen, w, h, gap int) (x, y int) {
	free := s.Work
	if free.Empty() {
		free = s.All
	}
	cx, cy := (c.Icon.L+c.Icon.R)/2, (c.Icon.T+c.Icon.B)/2
	edge := side(c, s, free, cx, cy)
	// The taskbar may lie over the free area: one that hides itself.
	if c.Bar.overlaps(s.All) && barSide(c.Bar, s.All) == edge {
		switch edge {
		case Left:
			free.L = max(free.L, c.Bar.R)
		case Top:
			free.T = max(free.T, c.Bar.B)
		case Right:
			free.R = min(free.R, c.Bar.L)
		case Bottom:
			free.B = min(free.B, c.Bar.T)
		}
	} else if s.Work == s.All {
		// Nothing says how wide the taskbar is: keep clear of the icon.
		switch edge {
		case Left:
			free.L = max(free.L, c.Icon.R)
		case Top:
			free.T = max(free.T, c.Icon.B)
		case Right:
			free.R = min(free.R, c.Icon.L)
		case Bottom:
			free.B = min(free.B, c.Icon.T)
		}
	}
	x, y = cx-w/2, cy-h/2
	switch edge {
	case Left:
		x = free.L + gap
	case Top:
		y = free.T + gap
	case Right:
		x = free.R - gap - w
	default:
		y = free.B - gap - h
	}
	return inside(x, w, gap, free.L, free.R, s.All.L, s.All.R), inside(y, h, gap, free.T, free.B, s.All.T, s.All.B)
}

// side is where the taskbar is, from the surest sign to the weakest.
func side(c Click, s Screen, free Rect, cx, cy int) Edge {
	// The icon lies outside what is left free: that side.
	switch {
	case cy >= free.B:
		return Bottom
	case cy < free.T:
		return Top
	case cx >= free.R:
		return Right
	case cx < free.L:
		return Left
	}
	// The system told, and it is this screen's taskbar.
	if c.Bar.overlaps(s.All) {
		return barSide(c.Bar, s.All)
	}
	// Inside it, as an icon among the hidden ones is: the side something is
	// taken off.
	switch {
	case free.B < s.All.B:
		return Bottom
	case free.T > s.All.T:
		return Top
	case free.R < s.All.R:
		return Right
	case free.L > s.All.L:
		return Left
	}
	// The nearest edge of the screen; the bottom where nothing is nearer.
	best, edge := s.All.B-cy, Bottom
	for _, o := range []struct {
		d int
		e Edge
	}{{cy - s.All.T, Top}, {s.All.R - cx, Right}, {cx - s.All.L, Left}} {
		if o.d < best {
			best, edge = o.d, o.e
		}
	}
	return edge
}

// barSide tells by its shape and its place which side a taskbar lies on.
func barSide(bar, all Rect) Edge {
	if bar.R-bar.L > bar.B-bar.T {
		if bar.T+bar.B < all.T+all.B {
			return Top
		}
		return Bottom
	}
	if bar.L+bar.R < all.L+all.R {
		return Left
	}
	return Right
}

// inside keeps [v, v+size] gap away from the ends of the free stretch where
// there is room, and on the screen in any case.
func inside(v, size, gap, from, to, allFrom, allTo int) int {
	if size+2*gap <= to-from {
		return min(max(v, from+gap), to-gap-size)
	}
	v = min(max(v, from), to-size)
	return max(min(v, allTo-size), allFrom)
}
