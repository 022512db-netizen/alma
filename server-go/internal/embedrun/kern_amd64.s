#include "textflag.h"

// The bytes are multiplied as int16 in pairs of k, VPMADDWD adding each
// pair's two products: at most 2*128*128, so nothing saturates.

DATA ones16<>+0(SB)/8, $0x0001000100010001
DATA ones16<>+8(SB)/8, $0x0001000100010001
DATA ones16<>+16(SB)/8, $0x0001000100010001
DATA ones16<>+24(SB)/8, $0x0001000100010001
GLOBL ones16<>(SB), RODATA|NOPTR, $32

// func qpack16(dst, src *byte, stride, blocks int, flip uint64, sum *int32)
//
// Two rows of sixteen bytes become one vector, each column's two values
// side by side.
TEXT ·qpack16(SB), NOSPLIT, $0-48
	MOVQ dst+0(FP), DI
	MOVQ src+8(FP), SI
	MOVQ stride+16(FP), DX
	MOVQ blocks+24(FP), CX
	MOVQ sum+40(FP), R8
	SHLQ $3, CX
	VPBROADCASTQ flip+32(FP), X7
	VMOVDQU ones16<>(SB), Y6
	VPXOR Y0, Y0, Y0
	VPXOR Y1, Y1, Y1
pack:
	VPXOR (SI), X7, X2
	VPXOR (SI)(DX*1), X7, X3
	LEAQ (SI)(DX*2), SI
	VPUNPCKLBW X3, X2, X4
	VPUNPCKHBW X3, X2, X5
	VMOVDQU X4, (DI)
	VMOVDQU X5, 16(DI)
	ADDQ $32, DI
	VPMOVSXBW X4, Y4
	VPMOVSXBW X5, Y5
	VPMADDWD Y6, Y4, Y4
	VPMADDWD Y6, Y5, Y5
	VPADDD Y4, Y0, Y0
	VPADDD Y5, Y1, Y1
	DECQ CX
	JNE  pack
	VMOVDQU Y0, (R8)
	VMOVDQU Y1, 32(R8)
	VZEROUPPER
	RET

#define QROW(off, lo, hi) \
	VPBROADCASTD off(SP), Y10 \
	VPMADDWD Y8, Y10, Y11     \
	VPADDD Y11, lo, lo        \
	VPMADDWD Y9, Y10, Y12     \
	VPADDD Y12, hi, hi

#define QPAIR(k) \
	VPMOVSXBW (k*32)(DI), Y8    \
	VPMOVSXBW (k*32+16)(DI), Y9 \
	QROW((k*4), Y0, Y1)         \
	QROW((k*4+32), Y2, Y3)      \
	QROW((k*4+64), Y4, Y5)      \
	QROW((k*4+96), Y6, Y7)

// func qkern4x16(p *qargs)
TEXT ·qkern4x16(SB), NOSPLIT, $128-8
	MOVQ p+0(FP), AX
	MOVQ 0(AX), R8
	MOVQ 8(AX), R9
	MOVQ 16(AX), R10
	MOVQ 24(AX), R11
	MOVQ 64(AX), SI
	MOVQ 72(AX), DI
	MOVQ 80(AX), CX
	VPBROADCASTQ 88(AX), X15
	VMOVDQU (SI), Y0
	VMOVDQU 32(SI), Y1
	VMOVDQA Y0, Y2
	VMOVDQA Y1, Y3
	VMOVDQA Y0, Y4
	VMOVDQA Y1, Y5
	VMOVDQA Y0, Y6
	VMOVDQA Y1, Y7
	XORQ BX, BX
qloop:
	VPXOR (R8)(BX*1), X15, X8
	VPXOR (R9)(BX*1), X15, X9
	VPXOR (R10)(BX*1), X15, X10
	VPXOR (R11)(BX*1), X15, X11
	VPMOVSXBW X8, Y8
	VPMOVSXBW X9, Y9
	VPMOVSXBW X10, Y10
	VPMOVSXBW X11, Y11
	VMOVDQU Y8, 0(SP)
	VMOVDQU Y9, 32(SP)
	VMOVDQU Y10, 64(SP)
	VMOVDQU Y11, 96(SP)
	QPAIR(0)
	QPAIR(1)
	QPAIR(2)
	QPAIR(3)
	QPAIR(4)
	QPAIR(5)
	QPAIR(6)
	QPAIR(7)
	ADDQ $16, BX
	ADDQ $256, DI
	DECQ CX
	JNE  qloop
	MOVQ 32(AX), R8
	MOVQ 40(AX), R9
	MOVQ 48(AX), R10
	MOVQ 56(AX), R11
	VMOVDQU Y0, (R8)
	VMOVDQU Y1, 32(R8)
	VMOVDQU Y2, (R9)
	VMOVDQU Y3, 32(R9)
	VMOVDQU Y4, (R10)
	VMOVDQU Y5, 32(R10)
	VMOVDQU Y6, (R11)
	VMOVDQU Y7, 32(R11)
	VZEROUPPER
	RET

#define FROW(a, lo, hi) \
	VBROADCASTSS (a)(BX*4), Y10 \
	VMULPS Y8, Y10, Y11         \
	VADDPS Y11, lo, lo          \
	VMULPS Y9, Y10, Y12         \
	VADDPS Y12, hi, hi

// func fkern4x16(p *fargs)
//
// The sums run over k in order, each product rounded before it is added,
// as the compiler makes of acc += x*y on amd64: the same bits as the plain
// loop.
TEXT ·fkern4x16(SB), NOSPLIT, $0-8
	MOVQ p+0(FP), AX
	MOVQ 0(AX), R8
	MOVQ 8(AX), R9
	MOVQ 16(AX), R10
	MOVQ 24(AX), R11
	MOVQ 64(AX), DI
	MOVQ 72(AX), DX
	MOVQ 80(AX), CX
	VXORPS Y0, Y0, Y0
	VXORPS Y1, Y1, Y1
	VXORPS Y2, Y2, Y2
	VXORPS Y3, Y3, Y3
	VXORPS Y4, Y4, Y4
	VXORPS Y5, Y5, Y5
	VXORPS Y6, Y6, Y6
	VXORPS Y7, Y7, Y7
	XORQ BX, BX
floop:
	VMOVUPS (DI), Y8
	VMOVUPS 32(DI), Y9
	ADDQ DX, DI
	FROW(R8, Y0, Y1)
	FROW(R9, Y2, Y3)
	FROW(R10, Y4, Y5)
	FROW(R11, Y6, Y7)
	INCQ BX
	CMPQ BX, CX
	JNE  floop
	MOVQ 32(AX), R8
	MOVQ 40(AX), R9
	MOVQ 48(AX), R10
	MOVQ 56(AX), R11
	VMOVUPS Y0, (R8)
	VMOVUPS Y1, 32(R8)
	VMOVUPS Y2, (R9)
	VMOVUPS Y3, 32(R9)
	VMOVUPS Y4, (R10)
	VMOVUPS Y5, 32(R10)
	VMOVUPS Y6, (R11)
	VMOVUPS Y7, 32(R11)
	VZEROUPPER
	RET

// z = x OP y: the assembler's operands run y, x, z.
#define VBIN(OP) \
loop: \
	VMOVUPS (SI), Y0       \
	VMOVUPS 32(SI), Y1     \
	OP (DX), Y0, Y0        \
	OP 32(DX), Y1, Y1      \
	VMOVUPS Y0, (DI)       \
	VMOVUPS Y1, 32(DI)     \
	ADDQ R8, SI            \
	ADDQ R9, DX            \
	ADDQ $64, DI           \
	DECQ CX                \
	JNE loop               \
	VZEROUPPER             \
	RET

// func vadd16(z, x, y *float32, xinc, yinc, blocks int)
TEXT ·vadd16(SB), NOSPLIT, $0-48
	MOVQ z+0(FP), DI
	MOVQ x+8(FP), SI
	MOVQ y+16(FP), DX
	MOVQ xinc+24(FP), R8
	MOVQ yinc+32(FP), R9
	MOVQ blocks+40(FP), CX
	VBIN(VADDPS)

// func vsub16(z, x, y *float32, xinc, yinc, blocks int)
TEXT ·vsub16(SB), NOSPLIT, $0-48
	MOVQ z+0(FP), DI
	MOVQ x+8(FP), SI
	MOVQ y+16(FP), DX
	MOVQ xinc+24(FP), R8
	MOVQ yinc+32(FP), R9
	MOVQ blocks+40(FP), CX
	VBIN(VSUBPS)

// func vmul16(z, x, y *float32, xinc, yinc, blocks int)
TEXT ·vmul16(SB), NOSPLIT, $0-48
	MOVQ z+0(FP), DI
	MOVQ x+8(FP), SI
	MOVQ y+16(FP), DX
	MOVQ xinc+24(FP), R8
	MOVQ yinc+32(FP), R9
	MOVQ blocks+40(FP), CX
	VBIN(VMULPS)

// func vdiv16(z, x, y *float32, xinc, yinc, blocks int)
TEXT ·vdiv16(SB), NOSPLIT, $0-48
	MOVQ z+0(FP), DI
	MOVQ x+8(FP), SI
	MOVQ y+16(FP), DX
	MOVQ xinc+24(FP), R8
	MOVQ yinc+32(FP), R9
	MOVQ blocks+40(FP), CX
	VBIN(VDIVPS)

// func vrange16(x *float32, blocks int) (lo, hi float32)
TEXT ·vrange16(SB), NOSPLIT, $0-24
	MOVQ x+0(FP), SI
	MOVQ blocks+8(FP), CX
	VXORPS Y0, Y0, Y0
	VXORPS Y1, Y1, Y1
	VXORPS Y2, Y2, Y2
	VXORPS Y3, Y3, Y3
range:
	VMOVUPS (SI), Y4
	VMOVUPS 32(SI), Y5
	VMINPS Y0, Y4, Y0
	VMAXPS Y1, Y4, Y1
	VMINPS Y2, Y5, Y2
	VMAXPS Y3, Y5, Y3
	ADDQ $64, SI
	DECQ CX
	JNE  range
	VMINPS Y2, Y0, Y0
	VMAXPS Y3, Y1, Y1
	VEXTRACTF128 $1, Y0, X2
	VEXTRACTF128 $1, Y1, X3
	VMINPS X2, X0, X0
	VMAXPS X3, X1, X1
	VSHUFPS $0x4E, X0, X0, X2
	VSHUFPS $0x4E, X1, X1, X3
	VMINPS X2, X0, X0
	VMAXPS X3, X1, X1
	VSHUFPS $0xB1, X0, X0, X2
	VSHUFPS $0xB1, X1, X1, X3
	VMINPS X2, X0, X0
	VMAXPS X3, X1, X1
	VMOVSS X0, lo+16(FP)
	VMOVSS X1, hi+20(FP)
	VZEROUPPER
	RET

// func vmax16(x *float32, blocks int) float32
TEXT ·vmax16(SB), NOSPLIT, $0-20
	MOVQ x+0(FP), SI
	MOVQ blocks+8(FP), CX
	VMOVUPS (SI), Y0
	VMOVUPS 32(SI), Y1
max:
	VMAXPS (SI), Y0, Y0
	VMAXPS 32(SI), Y1, Y1
	ADDQ $64, SI
	DECQ CX
	JNE  max
	VMAXPS Y1, Y0, Y0
	VEXTRACTF128 $1, Y0, X1
	VMAXPS X1, X0, X0
	VSHUFPS $0x4E, X0, X0, X1
	VMAXPS X1, X0, X0
	VSHUFPS $0xB1, X0, X0, X1
	VMAXPS X1, X0, X0
	VMOVSS X0, ret+16(FP)
	VZEROUPPER
	RET

// func vquant16(q *byte, x *float32, scale float32, zp int32, blocks int)
TEXT ·vquant16(SB), NOSPLIT, $0-32
	MOVQ q+0(FP), DI
	MOVQ x+8(FP), SI
	VBROADCASTSS scale+16(FP), Y6
	MOVL zp+20(FP), AX
	VMOVD AX, X7
	VPBROADCASTD X7, Y7
	MOVQ blocks+24(FP), CX
quant:
	VMOVUPS (SI), Y0
	VMOVUPS 32(SI), Y1
	VDIVPS Y6, Y0, Y0
	VDIVPS Y6, Y1, Y1
	VCVTPS2DQ Y0, Y0
	VCVTPS2DQ Y1, Y1
	VPADDD Y7, Y0, Y0
	VPADDD Y7, Y1, Y1
	VPACKSSDW Y1, Y0, Y0
	VPERMQ $0xD8, Y0, Y0
	VEXTRACTI128 $1, Y0, X1
	VPACKUSWB X1, X0, X0
	VMOVDQU X0, (DI)
	ADDQ $64, SI
	ADDQ $16, DI
	DECQ CX
	JNE  quant
	VZEROUPPER
	RET

// func vfloat16(z *float32, x *int32, blocks int)
TEXT ·vfloat16(SB), NOSPLIT, $0-24
	MOVQ z+0(FP), DI
	MOVQ x+8(FP), SI
	MOVQ blocks+16(FP), CX
conv:
	VCVTDQ2PS (SI), Y0
	VCVTDQ2PS 32(SI), Y1
	VMOVUPS Y0, (DI)
	VMOVUPS Y1, 32(DI)
	ADDQ $64, SI
	ADDQ $64, DI
	DECQ CX
	JNE  conv
	VZEROUPPER
	RET

// func vquot16(y *float32, s float64, blocks int)
TEXT ·vquot16(SB), NOSPLIT, $0-24
	MOVQ y+0(FP), DI
	VBROADCASTSD s+8(FP), Y7
	MOVQ blocks+16(FP), CX
quot:
	VCVTPS2PD (DI), Y0
	VCVTPS2PD 16(DI), Y1
	VCVTPS2PD 32(DI), Y2
	VCVTPS2PD 48(DI), Y3
	VDIVPD Y7, Y0, Y0
	VDIVPD Y7, Y1, Y1
	VDIVPD Y7, Y2, Y2
	VDIVPD Y7, Y3, Y3
	VCVTPD2PSY Y0, X0
	VCVTPD2PSY Y1, X1
	VCVTPD2PSY Y2, X2
	VCVTPD2PSY Y3, X3
	VMOVUPS X0, (DI)
	VMOVUPS X1, 16(DI)
	VMOVUPS X2, 32(DI)
	VMOVUPS X3, 48(DI)
	ADDQ $64, DI
	DECQ CX
	JNE  quot
	VZEROUPPER
	RET
