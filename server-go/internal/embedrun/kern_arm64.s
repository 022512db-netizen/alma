#include "textflag.h"

// The vector forms Go's assembler has no name for (each checked against
// clang's encoding of the same line).
//
// SDOT Vd.4S, Vn.16B, Vm.4B[i]: each of Vd's four lanes gains the dot
// product of four signed bytes of Vn with lane i of Vm, modulo 2^32.
#define SDOT0(m, n, d) WORD $(0x4F80E000 | ((m)<<16) | ((n)<<5) | (d))
#define SDOT1(m, n, d) WORD $(0x4FA0E000 | ((m)<<16) | ((n)<<5) | (d))
#define SDOT2(m, n, d) WORD $(0x4F80E800 | ((m)<<16) | ((n)<<5) | (d))
#define SDOT3(m, n, d) WORD $(0x4FA0E800 | ((m)<<16) | ((n)<<5) | (d))
#define FADD4S(m, n, d) WORD $(0x4E20D400 | ((m)<<16) | ((n)<<5) | (d))
#define FSUB4S(m, n, d) WORD $(0x4EA0D400 | ((m)<<16) | ((n)<<5) | (d))
#define FMUL4S(m, n, d) WORD $(0x6E20DC00 | ((m)<<16) | ((n)<<5) | (d))
#define FDIV4S(m, n, d) WORD $(0x6E20FC00 | ((m)<<16) | ((n)<<5) | (d))
#define FMIN4S(m, n, d) WORD $(0x4EA0F400 | ((m)<<16) | ((n)<<5) | (d))
#define FMAX4S(m, n, d) WORD $(0x4E20F400 | ((m)<<16) | ((n)<<5) | (d))
#define FCVTNS4S(n, d) WORD $(0x4E21A800 | ((n)<<5) | (d))
#define SCVTF4S(n, d) WORD $(0x4E21D800 | ((n)<<5) | (d))
#define SQXTN4H(n, d) WORD $(0x0E614800 | ((n)<<5) | (d))
#define SQXTN8H(n, d) WORD $(0x4E614800 | ((n)<<5) | (d))
#define SQXTUN8B(n, d) WORD $(0x2E212800 | ((n)<<5) | (d))
#define SQXTUN16B(n, d) WORD $(0x6E212800 | ((n)<<5) | (d))

// func qpack16(dst, src *byte, stride, blocks int, flip uint64, sum *int32)
//
// Four rows of sixteen bytes become four vectors, each holding four
// columns' four values side by side, as SDOT reads them.
TEXT ·qpack16(SB), NOSPLIT, $0-48
	MOVD dst+0(FP), R0
	MOVD src+8(FP), R1
	MOVD stride+16(FP), R2
	MOVD blocks+24(FP), R3
	MOVD flip+32(FP), R4
	MOVD sum+40(FP), R5
	LSL  $2, R3, R3
	VDUP R4, V28.D2
	VMOVI $1, V29.B16
	VEOR V0.B16, V0.B16, V0.B16
	VEOR V1.B16, V1.B16, V1.B16
	VEOR V2.B16, V2.B16, V2.B16
	VEOR V3.B16, V3.B16, V3.B16
pack:
	VLD1 (R1), [V16.B16]
	ADD  R2, R1, R1
	VLD1 (R1), [V17.B16]
	ADD  R2, R1, R1
	VLD1 (R1), [V18.B16]
	ADD  R2, R1, R1
	VLD1 (R1), [V19.B16]
	ADD  R2, R1, R1
	VEOR V28.B16, V16.B16, V16.B16
	VEOR V28.B16, V17.B16, V17.B16
	VEOR V28.B16, V18.B16, V18.B16
	VEOR V28.B16, V19.B16, V19.B16
	VZIP1 V18.B16, V16.B16, V20.B16
	VZIP2 V18.B16, V16.B16, V21.B16
	VZIP1 V19.B16, V17.B16, V22.B16
	VZIP2 V19.B16, V17.B16, V23.B16
	VZIP1 V22.B16, V20.B16, V24.B16
	VZIP2 V22.B16, V20.B16, V25.B16
	VZIP1 V23.B16, V21.B16, V26.B16
	VZIP2 V23.B16, V21.B16, V27.B16
	SDOT0(29, 24, 0)
	SDOT0(29, 25, 1)
	SDOT0(29, 26, 2)
	SDOT0(29, 27, 3)
	VST1.P [V24.B16, V25.B16, V26.B16, V27.B16], 64(R0)
	SUBS $1, R3, R3
	BNE  pack
	VST1 [V0.S4, V1.S4, V2.S4, V3.S4], (R5)
	RET

#define QSTEP(DOT) \
	VLD1.P 64(R10), [V16.B16, V17.B16, V18.B16, V19.B16] \
	DOT(24, 16, 0)  \
	DOT(24, 17, 1)  \
	DOT(24, 18, 2)  \
	DOT(24, 19, 3)  \
	DOT(25, 16, 4)  \
	DOT(25, 17, 5)  \
	DOT(25, 18, 6)  \
	DOT(25, 19, 7)  \
	DOT(26, 16, 8)  \
	DOT(26, 17, 9)  \
	DOT(26, 18, 10) \
	DOT(26, 19, 11) \
	DOT(27, 16, 12) \
	DOT(27, 17, 13) \
	DOT(27, 18, 14) \
	DOT(27, 19, 15)

// func qkern4x16(p *qargs)
TEXT ·qkern4x16(SB), NOSPLIT, $0-8
	MOVD p+0(FP), R0
	LDP  0(R0), (R1, R2)
	LDP  16(R0), (R3, R4)
	LDP  32(R0), (R5, R6)
	LDP  48(R0), (R7, R8)
	LDP  64(R0), (R9, R10)
	LDP  80(R0), (R11, R12)
	VDUP R12, V28.D2
	VLD1 (R9), [V0.S4, V1.S4, V2.S4, V3.S4]
	VLD1 (R9), [V4.S4, V5.S4, V6.S4, V7.S4]
	VLD1 (R9), [V8.S4, V9.S4, V10.S4, V11.S4]
	VLD1 (R9), [V12.S4, V13.S4, V14.S4, V15.S4]
qloop:
	VLD1.P 16(R1), [V24.B16]
	VLD1.P 16(R2), [V25.B16]
	VLD1.P 16(R3), [V26.B16]
	VLD1.P 16(R4), [V27.B16]
	VEOR V28.B16, V24.B16, V24.B16
	VEOR V28.B16, V25.B16, V25.B16
	VEOR V28.B16, V26.B16, V26.B16
	VEOR V28.B16, V27.B16, V27.B16
	QSTEP(SDOT0)
	QSTEP(SDOT1)
	QSTEP(SDOT2)
	QSTEP(SDOT3)
	SUBS $1, R11, R11
	BNE  qloop
	VST1 [V0.S4, V1.S4, V2.S4, V3.S4], (R5)
	VST1 [V4.S4, V5.S4, V6.S4, V7.S4], (R6)
	VST1 [V8.S4, V9.S4, V10.S4, V11.S4], (R7)
	VST1 [V12.S4, V13.S4, V14.S4, V15.S4], (R8)
	RET

// func fkern4x16(p *fargs)
//
// The sums run over k in order with fused multiply-adds, as the compiler
// makes of acc += x*y on arm64: the same bits as the plain loop.
TEXT ·fkern4x16(SB), NOSPLIT, $0-8
	MOVD p+0(FP), R0
	LDP  0(R0), (R1, R2)
	LDP  16(R0), (R3, R4)
	LDP  32(R0), (R5, R6)
	LDP  48(R0), (R7, R8)
	LDP  64(R0), (R9, R10)
	MOVD 80(R0), R11
	VEOR V0.B16, V0.B16, V0.B16
	VEOR V1.B16, V1.B16, V1.B16
	VEOR V2.B16, V2.B16, V2.B16
	VEOR V3.B16, V3.B16, V3.B16
	VEOR V4.B16, V4.B16, V4.B16
	VEOR V5.B16, V5.B16, V5.B16
	VEOR V6.B16, V6.B16, V6.B16
	VEOR V7.B16, V7.B16, V7.B16
	VEOR V8.B16, V8.B16, V8.B16
	VEOR V9.B16, V9.B16, V9.B16
	VEOR V10.B16, V10.B16, V10.B16
	VEOR V11.B16, V11.B16, V11.B16
	VEOR V12.B16, V12.B16, V12.B16
	VEOR V13.B16, V13.B16, V13.B16
	VEOR V14.B16, V14.B16, V14.B16
	VEOR V15.B16, V15.B16, V15.B16
floop:
	VLD1 (R9), [V16.S4, V17.S4, V18.S4, V19.S4]
	ADD  R10, R9, R9
	VLD1R.P 4(R1), [V20.S4]
	VLD1R.P 4(R2), [V21.S4]
	VLD1R.P 4(R3), [V22.S4]
	VLD1R.P 4(R4), [V23.S4]
	VFMLA V20.S4, V16.S4, V0.S4
	VFMLA V20.S4, V17.S4, V1.S4
	VFMLA V20.S4, V18.S4, V2.S4
	VFMLA V20.S4, V19.S4, V3.S4
	VFMLA V21.S4, V16.S4, V4.S4
	VFMLA V21.S4, V17.S4, V5.S4
	VFMLA V21.S4, V18.S4, V6.S4
	VFMLA V21.S4, V19.S4, V7.S4
	VFMLA V22.S4, V16.S4, V8.S4
	VFMLA V22.S4, V17.S4, V9.S4
	VFMLA V22.S4, V18.S4, V10.S4
	VFMLA V22.S4, V19.S4, V11.S4
	VFMLA V23.S4, V16.S4, V12.S4
	VFMLA V23.S4, V17.S4, V13.S4
	VFMLA V23.S4, V18.S4, V14.S4
	VFMLA V23.S4, V19.S4, V15.S4
	SUBS $1, R11, R11
	BNE  floop
	VST1 [V0.S4, V1.S4, V2.S4, V3.S4], (R5)
	VST1 [V4.S4, V5.S4, V6.S4, V7.S4], (R6)
	VST1 [V8.S4, V9.S4, V10.S4, V11.S4], (R7)
	VST1 [V12.S4, V13.S4, V14.S4, V15.S4], (R8)
	RET

#define VBIN(OP) \
loop: \
	VLD1 (R1), [V0.S4, V1.S4, V2.S4, V3.S4] \
	VLD1 (R2), [V4.S4, V5.S4, V6.S4, V7.S4] \
	ADD R3, R1, R1 \
	ADD R4, R2, R2 \
	OP(4, 0, 16) \
	OP(5, 1, 17) \
	OP(6, 2, 18) \
	OP(7, 3, 19) \
	VST1.P [V16.S4, V17.S4, V18.S4, V19.S4], 64(R0) \
	SUBS $1, R5, R5 \
	BNE loop \
	RET

// func vadd16(z, x, y *float32, xinc, yinc, blocks int)
TEXT ·vadd16(SB), NOSPLIT, $0-48
	MOVD z+0(FP), R0
	MOVD x+8(FP), R1
	MOVD y+16(FP), R2
	MOVD xinc+24(FP), R3
	MOVD yinc+32(FP), R4
	MOVD blocks+40(FP), R5
	VBIN(FADD4S)

// func vsub16(z, x, y *float32, xinc, yinc, blocks int)
TEXT ·vsub16(SB), NOSPLIT, $0-48
	MOVD z+0(FP), R0
	MOVD x+8(FP), R1
	MOVD y+16(FP), R2
	MOVD xinc+24(FP), R3
	MOVD yinc+32(FP), R4
	MOVD blocks+40(FP), R5
	VBIN(FSUB4S)

// func vmul16(z, x, y *float32, xinc, yinc, blocks int)
TEXT ·vmul16(SB), NOSPLIT, $0-48
	MOVD z+0(FP), R0
	MOVD x+8(FP), R1
	MOVD y+16(FP), R2
	MOVD xinc+24(FP), R3
	MOVD yinc+32(FP), R4
	MOVD blocks+40(FP), R5
	VBIN(FMUL4S)

// func vdiv16(z, x, y *float32, xinc, yinc, blocks int)
TEXT ·vdiv16(SB), NOSPLIT, $0-48
	MOVD z+0(FP), R0
	MOVD x+8(FP), R1
	MOVD y+16(FP), R2
	MOVD xinc+24(FP), R3
	MOVD yinc+32(FP), R4
	MOVD blocks+40(FP), R5
	VBIN(FDIV4S)

// func vrange16(x *float32, blocks int) (lo, hi float32)
TEXT ·vrange16(SB), NOSPLIT, $0-24
	MOVD x+0(FP), R1
	MOVD blocks+8(FP), R5
	VEOR V0.B16, V0.B16, V0.B16
	VEOR V1.B16, V1.B16, V1.B16
	VEOR V2.B16, V2.B16, V2.B16
	VEOR V3.B16, V3.B16, V3.B16
range:
	VLD1.P 64(R1), [V4.S4, V5.S4, V6.S4, V7.S4]
	FMIN4S(4, 0, 0)
	FMAX4S(4, 1, 1)
	FMIN4S(5, 2, 2)
	FMAX4S(5, 3, 3)
	FMIN4S(6, 0, 0)
	FMAX4S(6, 1, 1)
	FMIN4S(7, 2, 2)
	FMAX4S(7, 3, 3)
	SUBS $1, R5, R5
	BNE  range
	FMIN4S(2, 0, 0)
	FMAX4S(3, 1, 1)
	VEXT $8, V0.B16, V0.B16, V2.B16
	VEXT $8, V1.B16, V1.B16, V3.B16
	FMIN4S(2, 0, 0)
	FMAX4S(3, 1, 1)
	VDUP V0.S[1], V2.S4
	VDUP V1.S[1], V3.S4
	FMIN4S(2, 0, 0)
	FMAX4S(3, 1, 1)
	FMOVS F0, lo+16(FP)
	FMOVS F1, hi+20(FP)
	RET

// func vquant16(q *byte, x *float32, scale float32, zp int32, blocks int)
TEXT ·vquant16(SB), NOSPLIT, $0-32
	MOVD q+0(FP), R0
	MOVD x+8(FP), R1
	MOVWU scale+16(FP), R2
	MOVWU zp+20(FP), R3
	MOVD blocks+24(FP), R5
	VDUP R2, V30.S4
	VDUP R3, V31.S4
quant:
	VLD1.P 64(R1), [V0.S4, V1.S4, V2.S4, V3.S4]
	FDIV4S(30, 0, 0)
	FDIV4S(30, 1, 1)
	FDIV4S(30, 2, 2)
	FDIV4S(30, 3, 3)
	FCVTNS4S(0, 0)
	FCVTNS4S(1, 1)
	FCVTNS4S(2, 2)
	FCVTNS4S(3, 3)
	VADD V31.S4, V0.S4, V0.S4
	VADD V31.S4, V1.S4, V1.S4
	VADD V31.S4, V2.S4, V2.S4
	VADD V31.S4, V3.S4, V3.S4
	SQXTN4H(0, 4)
	SQXTN8H(1, 4)
	SQXTN4H(2, 5)
	SQXTN8H(3, 5)
	SQXTUN8B(4, 6)
	SQXTUN16B(5, 6)
	VST1.P [V6.B16], 16(R0)
	SUBS $1, R5, R5
	BNE  quant
	RET

// func vfloat16(z *float32, x *int32, blocks int)
TEXT ·vfloat16(SB), NOSPLIT, $0-24
	MOVD z+0(FP), R0
	MOVD x+8(FP), R1
	MOVD blocks+16(FP), R5
conv:
	VLD1.P 64(R1), [V0.S4, V1.S4, V2.S4, V3.S4]
	SCVTF4S(0, 0)
	SCVTF4S(1, 1)
	SCVTF4S(2, 2)
	SCVTF4S(3, 3)
	VST1.P [V0.S4, V1.S4, V2.S4, V3.S4], 64(R0)
	SUBS $1, R5, R5
	BNE  conv
	RET

#define FMAX2D(m, n, d) WORD $(0x4E60F400 | ((m)<<16) | ((n)<<5) | (d))
#define FSUB2D(m, n, d) WORD $(0x4EE0D400 | ((m)<<16) | ((n)<<5) | (d))
#define FMUL2D(m, n, d) WORD $(0x6E60DC00 | ((m)<<16) | ((n)<<5) | (d))
#define FDIV2D(m, n, d) WORD $(0x6E60FC00 | ((m)<<16) | ((n)<<5) | (d))
#define FCVTZS2D(n, d) WORD $(0x4EE1B800 | ((n)<<5) | (d))
#define SCVTF2D(n, d) WORD $(0x4E61D800 | ((n)<<5) | (d))
#define FCVTL(n, d) WORD $(0x0E617800 | ((n)<<5) | (d))
#define FCVTL2(n, d) WORD $(0x4E617800 | ((n)<<5) | (d))
#define FCVTN(n, d) WORD $(0x0E616800 | ((n)<<5) | (d))
#define FCVTN2(n, d) WORD $(0x4E616800 | ((n)<<5) | (d))

#define CONST2D(bits, v) \
	MOVD $(bits), R6 \
	VDUP R6, v.D2

// EXP2D makes the two float64s of V(x), none above 0, their exponentials:
// the steps of math.archExp (exp_arm64.s) one for one, so the same bits.
// Below -700 it answers for -700, which as a float32 is the same 0.
//
//	k = trunc(log2e*x - 0.5), hi = x - k*ln2hi, lo = k*ln2lo, r = hi - lo
//	c = r - t*(P1 + t*(P2 + t*(P3 + t*(P4 + t*P5)))), t = r*r
//	(1 - ((lo - r*c/(2-c)) - hi)) * 2**k
#define EXP2D(x, X, K, KF, LO, R, T, P, C, k, kf, lo, r, t, p, c) \
	FMAX2D(20, x, x)                     \
	VORR V21.B16, V21.B16, K.B16         \
	VFMLA V22.D2, X.D2, K.D2             \
	FCVTZS2D(k, k)                       \
	SCVTF2D(k, kf)                       \
	VFMLS V23.D2, KF.D2, X.D2            \
	FMUL2D(24, kf, lo)                   \
	FSUB2D(lo, x, r)                     \
	FMUL2D(r, r, t)                      \
	VORR V26.B16, V26.B16, P.B16         \
	VFMLA V25.D2, T.D2, P.D2             \
	VORR V27.B16, V27.B16, C.B16         \
	VFMLA P.D2, T.D2, C.D2               \
	VORR V28.B16, V28.B16, P.B16         \
	VFMLA C.D2, T.D2, P.D2               \
	VORR V29.B16, V29.B16, KF.B16        \
	VFMLA P.D2, T.D2, KF.D2              \
	VORR R.B16, R.B16, C.B16             \
	VFMLS KF.D2, T.D2, C.D2              \
	FMUL2D(c, r, p)                      \
	FSUB2D(c, 31, t)                     \
	FDIV2D(t, p, p)                      \
	FSUB2D(p, lo, p)                     \
	FSUB2D(x, p, p)                      \
	FSUB2D(p, 30, p)                     \
	VSHL $52, K.D2, K.D2                 \
	VADD K.D2, P.D2, X.D2

// func vexp16(y, x *float32, m float32, blocks int)
TEXT ·vexp16(SB), NOSPLIT, $0-32
	MOVD y+0(FP), R0
	MOVD x+8(FP), R1
	MOVWU m+16(FP), R2
	MOVD blocks+24(FP), R5
	LSL  $2, R5, R5
	VDUP R2, V19.S4
	CONST2D(0xC085E00000000000, V20) // -700
	CONST2D(0xBFE0000000000000, V21) // -0.5
	CONST2D(0x3FF71547652B82FE, V22) // log2(e)
	CONST2D(0x3FE62E42FEE00000, V23) // ln2 high
	CONST2D(0x3DEA39EF35793C76, V24) // ln2 low
	CONST2D(0x3E66376972BEA4D0, V25) // P5
	CONST2D(0xBEBBBD41C5D26BF1, V26) // P4
	CONST2D(0x3F11566AAF25DE2C, V27) // P3
	CONST2D(0xBF66C16C16BEBD93, V28) // P2
	CONST2D(0x3FC5555555555555, V29) // P1
	CONST2D(0x3FF0000000000000, V30) // 1
	CONST2D(0x4000000000000000, V31) // 2
exp:
	VLD1.P 16(R1), [V0.S4]
	FSUB4S(19, 0, 0)
	FCVTL2(0, 1)
	FCVTL(0, 0)
	EXP2D(0, V0, V2, V3, V4, V5, V6, V7, V8, 2, 3, 4, 5, 6, 7, 8)
	EXP2D(1, V1, V9, V10, V11, V12, V13, V14, V15, 9, 10, 11, 12, 13, 14, 15)
	FCVTN(0, 0)
	FCVTN2(1, 0)
	VST1.P [V0.S4], 16(R0)
	SUBS $1, R5, R5
	BNE  exp
	RET

// func vmax16(x *float32, blocks int) float32
TEXT ·vmax16(SB), NOSPLIT, $0-20
	MOVD x+0(FP), R1
	MOVD blocks+8(FP), R5
	VLD1 (R1), [V0.S4, V1.S4, V2.S4, V3.S4]
max:
	VLD1.P 64(R1), [V4.S4, V5.S4, V6.S4, V7.S4]
	FMAX4S(4, 0, 0)
	FMAX4S(5, 1, 1)
	FMAX4S(6, 2, 2)
	FMAX4S(7, 3, 3)
	SUBS $1, R5, R5
	BNE  max
	FMAX4S(1, 0, 0)
	FMAX4S(3, 2, 2)
	FMAX4S(2, 0, 0)
	VEXT $8, V0.B16, V0.B16, V1.B16
	FMAX4S(1, 0, 0)
	VDUP V0.S[1], V1.S4
	FMAX4S(1, 0, 0)
	FMOVS F0, ret+16(FP)
	RET

// func vquot16(y *float32, s float64, blocks int)
TEXT ·vquot16(SB), NOSPLIT, $0-24
	MOVD y+0(FP), R0
	MOVD s+8(FP), R2
	MOVD blocks+16(FP), R5
	VDUP R2, V31.D2
quot:
	VLD1 (R0), [V0.S4, V1.S4, V2.S4, V3.S4]
	FCVTL2(0, 4)
	FCVTL(0, 0)
	FCVTL2(1, 5)
	FCVTL(1, 1)
	FCVTL2(2, 6)
	FCVTL(2, 2)
	FCVTL2(3, 7)
	FCVTL(3, 3)
	FDIV2D(31, 0, 0)
	FDIV2D(31, 4, 4)
	FDIV2D(31, 1, 1)
	FDIV2D(31, 5, 5)
	FDIV2D(31, 2, 2)
	FDIV2D(31, 6, 6)
	FDIV2D(31, 3, 3)
	FDIV2D(31, 7, 7)
	FCVTN(0, 0)
	FCVTN2(4, 0)
	FCVTN(1, 1)
	FCVTN2(5, 1)
	FCVTN(2, 2)
	FCVTN2(6, 2)
	FCVTN(3, 3)
	FCVTN2(7, 3)
	VST1.P [V0.S4, V1.S4, V2.S4, V3.S4], 64(R0)
	SUBS $1, R5, R5
	BNE  quot
	RET
