// Package qr draws QR codes for short texts: byte mode, medium error correction, versions 1 to 10.
package qr

import (
	"errors"
	"fmt"
	"strings"
)

// error correction bytes per block, then groups of (blocks, data bytes per block)
var layout = [11][5]int{{}, {10, 1, 16}, {16, 1, 28}, {26, 1, 44}, {18, 2, 32}, {24, 2, 43}, {16, 4, 27}, {18, 4, 31}, {22, 2, 38, 2, 39}, {22, 3, 36, 2, 37}, {26, 4, 43, 1, 44}}
var align = [11][]int{nil, nil, {6, 18}, {6, 22}, {6, 26}, {6, 30}, {6, 34}, {6, 22, 38}, {6, 24, 42}, {6, 26, 46}, {6, 28, 50}}
var exp, log [256]int

func init() {
	x := 1
	for i := range 255 {
		exp[i], log[x] = x, i
		if x <<= 1; x > 255 {
			x ^= 0x11d
		}
	}
}

func mul(a, b int) int {
	if a == 0 || b == 0 {
		return 0
	}
	return exp[(log[a]+log[b])%255]
}

func correction(data []byte, n int) []byte {
	gen := []int{1}
	for i := range n {
		next := make([]int, len(gen)+1)
		for j, g := range gen {
			next[j] ^= g
			next[j+1] ^= mul(g, exp[i])
		}
		gen = next
	}
	rem := make([]int, len(data)+n)
	for i, b := range data {
		rem[i] = int(b)
	}
	for i := range data {
		if f := rem[i]; f != 0 {
			for j, g := range gen {
				rem[i+j] ^= mul(g, f)
			}
		}
	}
	out := make([]byte, n)
	for i := range out {
		out[i] = byte(rem[len(data)+i])
	}
	return out
}

func codewords(s string) (int, []byte, error) {
	for v := 1; v <= 10; v++ {
		l := layout[v]
		total, count := l[1]*l[2]+l[3]*l[4], 8
		if v == 10 {
			count = 16
		}
		if 4+count+8*len(s) > total*8 {
			continue
		}
		bits := []byte{}
		put := func(x, n int) {
			for i := n - 1; i >= 0; i-- {
				bits = append(bits, byte(x>>i&1))
			}
		}
		put(4, 4)
		put(len(s), count)
		for i := range len(s) {
			put(int(s[i]), 8)
		}
		put(0, min(4, total*8-len(bits)))
		for len(bits)%8 != 0 {
			bits = append(bits, 0)
		}
		for pad := 0xec; len(bits) < total*8; pad ^= 0xec ^ 0x11 {
			put(pad, 8)
		}
		data := make([]byte, total)
		for i, b := range bits {
			data[i/8] |= b << (7 - i%8)
		}
		blocks, checks, at := [][]byte{}, [][]byte{}, 0
		for g := 1; g <= 3; g += 2 {
			for range l[g] {
				b := data[at : at+l[g+1]]
				at += l[g+1]
				blocks, checks = append(blocks, b), append(checks, correction(b, l[0]))
			}
		}
		out := []byte{}
		for i := range max(l[2], l[4]) {
			for _, b := range blocks {
				if i < len(b) {
					out = append(out, b[i])
				}
			}
		}
		for i := range l[0] {
			for _, c := range checks {
				out = append(out, c[i])
			}
		}
		return v, out, nil
	}
	return 0, nil, errors.New("text is too long for a QR code")
}

func remainder(x, poly, bits int) int {
	r := x << bits
	top := 0
	for p := poly; p > 1; p >>= 1 {
		top++
	}
	for i := 30; i >= top; i-- {
		if r>>i&1 == 1 {
			r ^= poly << (i - top)
		}
	}
	return x<<bits | r
}

func masked(m, x, y int) bool {
	switch m {
	case 0:
		return (x+y)%2 == 0
	case 1:
		return y%2 == 0
	case 2:
		return x%3 == 0
	case 3:
		return (x+y)%3 == 0
	case 4:
		return (y/2+x/3)%2 == 0
	case 5:
		return x*y%2+x*y%3 == 0
	case 6:
		return (x*y%2+x*y%3)%2 == 0
	}
	return ((x+y)%2+x*y%3)%2 == 0
}

// Encode returns the modules of the code, true for dark, addressed as [y][x].
func Encode(s string) ([][]bool, error) {
	v, data, err := codewords(s)
	if err != nil {
		return nil, err
	}
	n := 17 + 4*v
	dark, fixed := make([][]bool, n), make([][]bool, n)
	for i := range n {
		dark[i], fixed[i] = make([]bool, n), make([]bool, n)
	}
	set := func(x, y int, d bool) {
		if x >= 0 && y >= 0 && x < n && y < n {
			dark[y][x], fixed[y][x] = d, true
		}
	}
	for i := range n {
		set(6, i, i%2 == 0)
		set(i, 6, i%2 == 0)
	}
	for _, c := range [][2]int{{3, 3}, {n - 4, 3}, {3, n - 4}} {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				r := max(dx, -dx, dy, -dy)
				set(c[0]+dx, c[1]+dy, r != 2 && r != 4)
			}
		}
	}
	for i, y := range align[v] {
		for j, x := range align[v] {
			last := len(align[v]) - 1
			if (i == 0 && j == 0) || (i == 0 && j == last) || (i == last && j == 0) {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					set(x+dx, y+dy, max(dx, -dx, dy, -dy) != 1)
				}
			}
		}
	}
	if v >= 7 {
		info := remainder(v, 0x1f25, 12)
		for i := range 18 {
			b := info>>i&1 == 1
			set(n-11+i%3, i/3, b)
			set(i/3, n-11+i%3, b)
		}
	}
	format := func(m int) {
		f := remainder(m, 0x537, 10) ^ 0x5412 // level M is 00
		bit := func(i int) bool { return f>>i&1 == 1 }
		for i := 0; i <= 5; i++ {
			set(8, i, bit(i))
		}
		set(8, 7, bit(6))
		set(8, 8, bit(7))
		set(7, 8, bit(8))
		for i := 9; i < 15; i++ {
			set(14-i, 8, bit(i))
		}
		for i := range 8 {
			set(n-1-i, 8, bit(i))
		}
		for i := 8; i < 15; i++ {
			set(8, n-15+i, bit(i))
		}
		set(8, n-8, true)
	}
	format(0)
	i := 0
	for right := n - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for k := range n {
			y := k
			if (right+1)&2 == 0 {
				y = n - 1 - k
			}
			for j := range 2 {
				if x := right - j; !fixed[y][x] && i < len(data)*8 {
					dark[y][x] = data[i/8]>>(7-i%8)&1 == 1
					i++
				}
			}
		}
	}
	flip := func(m int) {
		for y := range n {
			for x := range n {
				if !fixed[y][x] && masked(m, x, y) {
					dark[y][x] = !dark[y][x]
				}
			}
		}
	}
	best, low := 0, 1<<30
	for m := range 8 {
		format(m)
		flip(m)
		if p := penalty(dark); p < low {
			best, low = m, p
		}
		flip(m)
	}
	format(best)
	flip(best)
	return dark, nil
}

func penalty(d [][]bool) int {
	n, p, total := len(d), 0, 0
	at := func(x, y int, turn bool) bool {
		if turn {
			return d[x][y]
		}
		return d[y][x]
	}
	finder := []bool{true, false, true, true, true, false, true}
	for _, turn := range []bool{false, true} {
		for y := range n {
			run := 1
			for x := 1; x <= n; x++ {
				if x < n && at(x, y, turn) == at(x-1, y, turn) {
					run++
					continue
				}
				if run >= 5 {
					p += run - 2
				}
				run = 1
			}
			for x := 0; x+7 <= n; x++ {
				ok := true
				for i, f := range finder {
					ok = ok && at(x+i, y, turn) == f
				}
				light := func(from int) bool {
					for i := from; i < from+4; i++ {
						if i >= 0 && i < n && at(i, y, turn) {
							return false
						}
					}
					return true
				}
				if ok && (light(x-4) || light(x+7)) {
					p += 40
				}
			}
		}
	}
	for y := range n {
		for x := range n {
			if d[y][x] {
				total++
			}
			if x+1 < n && y+1 < n && d[y][x] == d[y][x+1] && d[y][x] == d[y+1][x] && d[y][x] == d[y+1][x+1] {
				p += 3
			}
		}
	}
	off := total*20 - n*n*10
	return p + max(off, -off)/(n*n)*10
}

// SVG returns the code as a picture with the quiet zone that scanners need.
func SVG(s string) (string, error) {
	d, err := Encode(s)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for y, row := range d {
		for x, v := range row {
			if v {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+4, y+4)
			}
		}
	}
	n := len(d) + 8
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img" aria-label="QR code"><path fill="#fff" d="M0 0h%dv%dH0z"/><path d="%s"/></svg>`, n, n, n, n, b.String()), nil
}
