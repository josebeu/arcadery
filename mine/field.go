package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"runtime"
	"sync"
)

// field draws the window's background: one still frame of the Umbra smoke field, contour
// lines over near-black. `mine field <file.png> [moment]`: another moment, another shape.

const fieldW, fieldH, fieldSamples = 2880, 1800, 2

func fract(x float64) float64 { return x - math.Floor(x) }

func mix(a, b, t float64) float64 { return a + (b-a)*t }

func smooth(lo, hi, x float64) float64 {
	t := min(1, max(0, (x-lo)/(hi-lo)))
	return t * t * (3 - 2*t)
}

func hash(x, y float64) float64 { return fract(math.Sin(x*127.1+y*311.7) * 43758.5453123) }

func noise(x, y float64) float64 {
	cx, cy := math.Floor(x), math.Floor(y)
	u, v := x-cx, y-cy
	u, v = u*u*(3-2*u), v*v*(3-2*v)
	return mix(mix(hash(cx, cy), hash(cx+1, cy), u), mix(hash(cx, cy+1), hash(cx+1, cy+1), u), v)
}

func fbm(x, y float64) float64 {
	sum, weight := 0.0, 0.52
	for range 4 {
		sum += weight * noise(x, y)
		x, y = (0.82*x-0.57*y)*2.03+11.7, (0.57*x+0.82*y)*2.03+8.3
		weight *= 0.5
	}
	return sum
}

// smoke is the field's height at a point, and the second warp that tints it.
func smoke(x, y, t float64) (float64, float64) {
	a := fbm(x+t*0.72, y-t*0.38)
	b := fbm(x-t*0.31+a*1.28, y+t*0.57-a*1.28)
	return fbm(x+a*1.42+t*0.22, y+b*1.42+t*0.13), b
}

func drawField(w, h int, moment float64) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	light := make([][3]float64, w*h)
	step := 2.15 / float64(min(w, h)) / fieldSamples
	shade := func(px, py float64) [3]float64 {
		x, y, t := px*step, (float64(h*fieldSamples)-py)*step, moment*0.055
		f, warp := smoke(x, y, t)
		fx, _ := smoke(x+step, y, t)
		fy, _ := smoke(x, y+step, t)
		width := max((math.Abs(fx-f)+math.Abs(fy-f))*9*fieldSamples, 0.018)
		line := 1 - smooth(width, width*2.15, math.Abs(fract(f*9)-0.5))
		glow := smooth(0.30, 0.86, f)
		breath := 0.5 + 0.5*math.Sin(moment*0.085+warp*2.4)
		dx, dy := px/float64(w*fieldSamples)-0.54, 1-py/float64(h*fieldSamples)-0.48
		edge := 0.92 + 0.08*(1-smooth(0, 1.2, math.Hypot(dx, dy)))
		base, silver := [3]float64{0.027, 0.034, 0.031}, [3]float64{0.19, 0.215, 0.205}
		mint, ink := [3]float64{0.043, 0.22, 0.15}, [3]float64{0.11, 0.30, 0.22}
		var c [3]float64
		for i := range c {
			c[i] = (base[i] + mix(silver[i], mint[i], breath*0.24)*glow*0.18 + mix(0.22, ink[i], breath*0.18)*line*0.23) * edge
		}
		return c
	}
	each(h, func(y int) {
		for x := range w {
			var sum [3]float64
			for s := range fieldSamples * fieldSamples {
				c := shade(float64(x*fieldSamples+s%fieldSamples)+0.5, float64(y*fieldSamples+s/fieldSamples)+0.5)
				for i := range sum {
					sum[i] += c[i] / fieldSamples / fieldSamples
				}
			}
			light[y*w+x] = sum
		}
	})
	each(h, func(y int) {
		for x := range w {
			// A little noise, the same each time: without it the dark slopes show bands.
			grain := hash(float64(x), float64(y)) - 0.5
			var b [3]uint8
			for i, v := range light[y*w+x] {
				b[i] = uint8(min(255, max(0, v*255+0.5+grain)))
			}
			img.SetRGBA(x, y, color.RGBA{b[0], b[1], b[2], 255})
		}
	})
	return img
}

// each runs f for 0 to n-1 on every core.
func each(n int, f func(int)) {
	var wg sync.WaitGroup
	todo := make(chan int)
	for range runtime.NumCPU() {
		wg.Go(func() {
			for i := range todo {
				f(i)
			}
		})
	}
	for i := range n {
		todo <- i
	}
	close(todo)
	wg.Wait()
}

func field(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: arcadery field <file.png> [moment]")
	}
	moment := 0.0
	if len(args) > 1 {
		if _, err := fmt.Sscan(args[1], &moment); err != nil {
			return err
		}
	}
	f, err := os.Create(args[0])
	if err != nil {
		return err
	}
	if err := png.Encode(f, drawField(fieldW, fieldH, moment)); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
