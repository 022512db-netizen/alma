//go:build linux

#include "textflag.h"

// ucontext_t, as the kernel lays it out
#define uc_stack 16
#define uc_sp 432
#define SYS_sigaltstack 132
#define SS_DISABLE 2

// void gcSignal(int sig, siginfo_t *info, void *ucontext)
//
// A C signal handler with SA_ONSTACK and every signal blocked: see
// signals.go and signals_amd64.s. The registers it changes are the
// interrupted code's, which come back from the ucontext when it returns.
TEXT ·gcSignal(SB), NOSPLIT|NOFRAME, $0-0
	MOVD	uc_sp(R2), R9
	MOVD	·mainStackLo(SB), R10
	MOVD	·mainStackHi(SB), R11
	// The thread was in Go code, or this is a thread other than the main.
	CMP	R10, R9
	BLO	here
	CMP	R11, R9
	BHS	here
	// There was no alternate stack: this is the thread's own.
	MOVD	RSP, R12
	CMP	R10, R12
	BLO	switch
	CMP	R11, R12
	BLO	here

switch:
	MOVD	RSP, R19
	MOVD	R30, R20
	MOVD	R0, R21
	MOVD	R1, R22
	MOVD	R2, R23
	SUB	$32, R9, R9
	AND	$~15, R9, R9
	MOVD	R9, RSP
	// The alternate stack off, for the signal that comes a second time.
	MOVD	ZR, 0(RSP)
	MOVD	$SS_DISABLE, R10
	MOVD	R10, 8(RSP)
	MOVD	ZR, 16(RSP)
	MOVD	RSP, R0
	MOVD	ZR, R1
	MOVD	$SYS_sigaltstack, R8
	SVC
	MOVD	R21, R0
	MOVD	R22, R1
	MOVD	R23, R2
	MOVD	·gcHandler(SB), R9
	CALL	(R9)
	ADD	$uc_stack, R23, R0
	MOVD	ZR, R1
	MOVD	$SYS_sigaltstack, R8
	SVC
	MOVD	R19, RSP
	MOVD	R20, R30
	RET

here:
	MOVD	·gcHandler(SB), R9
	JMP	(R9)

// func gcSignalThunk() uintptr
TEXT ·gcSignalThunk(SB), NOSPLIT, $0-8
	MOVD	$·gcSignal(SB), R9
	MOVD	R9, ret+0(FP)
	RET
