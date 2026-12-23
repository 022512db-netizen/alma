package embedrun

import "golang.org/x/sys/cpu"

// AVX2: Intel since 2013, AMD since 2015.
var haveKernels = cpu.X86.HasAVX2
