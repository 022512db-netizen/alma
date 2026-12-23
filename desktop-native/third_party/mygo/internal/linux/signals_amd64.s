//go:build linux

#include "textflag.h"

// ucontext_t, as the kernel lays it out
#define uc_stack 16
#define uc_rsp 160
#define SYS_sigaltstack 131
#define SS_DISABLE 2

// void gcSignal(int sig, siginfo_t *info, void *ucontext)
//
// A C signal handler with SA_ONSTACK and every signal blocked: see
// signals.go. The registers it changes are the interrupted code's, which
// come back from the ucontext when it returns.
TEXT ·gcSignal(SB), NOSPLIT|NOFRAME, $0-0
	// The thread was in Go code, or this is a thread other than the main.
	MOVQ	uc_rsp(DX), AX
	CMPQ	AX, ·mainStackLo(SB)
	JCS	here
	CMPQ	AX, ·mainStackHi(SB)
	JCC	here
	// There was no alternate stack: this is the thread's own.
	CMPQ	SP, ·mainStackLo(SB)
	JCS	switch
	CMPQ	SP, ·mainStackHi(SB)
	JCS	here

switch:
	MOVQ	SP, BX
	MOVQ	DI, R12
	MOVQ	SI, R13
	MOVQ	DX, R14
	// Under the red zone of the interrupted code.
	LEAQ	-160(AX), CX
	ANDQ	$~15, CX
	MOVQ	CX, SP
	// The handler waits for the signal to come a second time. With the
	// alternate stack on and this code off it, the kernel would write that
	// one over the first, which is needed to return. The return turns it on
	// again too, from the ucontext.
	MOVQ	$0, 0(SP)
	MOVQ	$SS_DISABLE, 8(SP)
	MOVQ	$0, 16(SP)
	MOVQ	SP, DI
	XORL	SI, SI
	MOVL	$SYS_sigaltstack, AX
	SYSCALL
	MOVQ	R12, DI
	MOVQ	R13, SI
	MOVQ	R14, DX
	MOVQ	·gcHandler(SB), AX
	CALL	AX
	LEAQ	uc_stack(R14), DI
	XORL	SI, SI
	MOVL	$SYS_sigaltstack, AX
	SYSCALL
	MOVQ	BX, SP
	RET

here:
	MOVQ	·gcHandler(SB), AX
	JMP	AX

// func gcSignalThunk() uintptr
TEXT ·gcSignalThunk(SB), NOSPLIT, $0-8
	LEAQ	·gcSignal(SB), AX
	MOVQ	AX, ret+0(FP)
	RET
