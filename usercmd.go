package main

import (
	"math"

	"google.golang.org/protobuf/encoding/protowire"
)

// Teclas em CInButtonStatePB.buttonstate1 (mesmo mapa do demoparser, MIT).
const (
	btnFire    = 1 << 0
	btnJump    = 1 << 1
	btnDuck    = 1 << 2
	btnForward = 1 << 3
	btnBack    = 1 << 4
	btnUse     = 1 << 5
	btnLeft    = 1 << 9
	btnRight   = 1 << 10
	btnAttack2 = 1 << 11
	btnReload  = 1 << 13
	btnWalk    = 1 << 16
)

// userCmd é o que importa de um CSGOUserCmdPB: teclas, mira e movimento de um jogador num tick.
// A demo manda um comando completo de vez em quando e, no resto, só a diferença para o anterior
// (codegen_delta_encoder); este tipo guarda o último estado conhecido e aplica as diferenças.
type userCmd struct {
	Buttons          [3]uint64 // buttonstate1 = teclas seguradas
	Pitch, Yaw, Roll float32
	Fwd, Left        float32
	PawnHandle       uint32
}

const wireReset protowire.Type = 7 // no delta: volta o campo para o valor padrão

func defaultUserCmd() userCmd { return userCmd{PawnHandle: 0x00ffffff} }

// applyFull troca o estado por um comando completo (CMsgServerUserCmd.data).
func (u *userCmd) applyFull(b []byte) bool {
	next := defaultUserCmd()
	if !next.merge(b) {
		return false
	}
	*u = next
	return true
}

// applyDelta aplica um CMsgServerUserCmd.delta_data. Se algo vier quebrado, nada muda.
func (u *userCmd) applyDelta(b []byte) bool {
	next := *u
	if !next.merge(b) {
		return false
	}
	*u = next
	return true
}

func (u *userCmd) merge(b []byte) bool {
	return eachField(b, func(num protowire.Number, typ protowire.Type, val []byte, v uint64) bool {
		if num != 1 { // só o "base" (CBaseUserCmdPB) interessa
			return true
		}
		switch typ {
		case wireReset:
			d := defaultUserCmd()
			u.Buttons, u.Pitch, u.Yaw, u.Roll, u.Fwd, u.Left, u.PawnHandle = d.Buttons, 0, 0, 0, 0, 0, d.PawnHandle
			return true
		case protowire.BytesType:
			return u.mergeBase(val)
		}
		return false
	})
}

func (u *userCmd) mergeBase(b []byte) bool {
	return eachField(b, func(num protowire.Number, typ protowire.Type, val []byte, v uint64) bool {
		switch num {
		case 3: // buttons_pb
			if typ == wireReset {
				u.Buttons = [3]uint64{}
				return true
			}
			return typ == protowire.BytesType && eachField(val, func(n protowire.Number, t protowire.Type, _ []byte, x uint64) bool {
				if n < 1 || n > 3 {
					return true
				}
				switch t {
				case wireReset:
					u.Buttons[n-1] = 0
				case protowire.VarintType:
					u.Buttons[n-1] = x
				default:
					return false
				}
				return true
			})
		case 4: // viewangles
			if typ == wireReset {
				u.Pitch, u.Yaw, u.Roll = 0, 0, 0
				return true
			}
			angles := [3]*float32{&u.Pitch, &u.Yaw, &u.Roll}
			return typ == protowire.BytesType && eachField(val, func(n protowire.Number, t protowire.Type, _ []byte, x uint64) bool {
				if n < 1 || n > 3 {
					return true
				}
				switch t {
				case wireReset:
					*angles[n-1] = 0
				case protowire.Fixed32Type:
					*angles[n-1] = math.Float32frombits(uint32(x))
				default:
					return false
				}
				return true
			})
		case 5, 6: // forwardmove, leftmove
			dst := &u.Fwd
			if num == 6 {
				dst = &u.Left
			}
			switch typ {
			case wireReset:
				*dst = 0
			case protowire.Fixed32Type:
				*dst = math.Float32frombits(uint32(v))
			default:
				return false
			}
		case 14: // pawn_entity_handle
			switch typ {
			case wireReset:
				u.PawnHandle = 0x00ffffff
			case protowire.VarintType:
				u.PawnHandle = uint32(v)
			default:
				return false
			}
		}
		return true
	})
}

// eachField percorre uma mensagem protobuf aceitando também o tipo 7 do delta (sem conteúdo).
// "val" traz o conteúdo dos campos de bytes; "v" traz varint e fixed32/64.
func eachField(b []byte, fn func(num protowire.Number, typ protowire.Type, val []byte, v uint64) bool) bool {
	for len(b) > 0 {
		key, n := protowire.ConsumeVarint(b)
		if n < 0 {
			return false
		}
		b = b[n:]
		num, typ := protowire.Number(key>>3), protowire.Type(key&7)
		if num == 0 {
			return false
		}
		var val []byte
		var v uint64
		switch typ {
		case protowire.VarintType:
			v, n = protowire.ConsumeVarint(b)
		case protowire.Fixed64Type:
			v, n = protowire.ConsumeFixed64(b)
		case protowire.Fixed32Type:
			var x uint32
			x, n = protowire.ConsumeFixed32(b)
			v = uint64(x)
		case protowire.BytesType:
			val, n = protowire.ConsumeBytes(b)
		case wireReset:
			n = 0
		default:
			return false
		}
		if n < 0 {
			return false
		}
		b = b[n:]
		if !fn(num, typ, val, v) {
			return false
		}
	}
	return true
}
