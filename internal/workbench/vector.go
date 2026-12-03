package workbench

import "math"

type vec struct{ x, y, z float64 }

func (a vec) plus(b vec) vec      { return vec{a.x + b.x, a.y + b.y, a.z + b.z} }
func (a vec) minus(b vec) vec     { return vec{a.x - b.x, a.y - b.y, a.z - b.z} }
func (a vec) scale(f float64) vec { return vec{a.x * f, a.y * f, a.z * f} }
func (a vec) dot(b vec) float64   { return a.x*b.x + a.y*b.y + a.z*b.z }
func (a vec) cross(b vec) vec     { return vec{a.y*b.z - a.z*b.y, a.z*b.x - a.x*b.z, a.x*b.y - a.y*b.x} }
func (a vec) norm() float64       { return math.Sqrt(a.x*a.x + a.y*a.y + a.z*a.z) }
func (a vec) norm2() float64      { return a.x*a.x + a.y*a.y + a.z*a.z }
func (a vec) unit() vec           { return a.scale(1 / math.Sqrt(a.x*a.x+a.y*a.y+a.z*a.z)) }

const eps = 1e-12
