package recorder

// nativeRetryOn is G403's kill switch (ALMA_NODE_REC_NATIVE_GIVEUP=1): a
// failed daemon shot gives the daemon up for the run, as Node does.
func (r *Recorder) nativeRetryOn() bool {
	return r.opt.Getenv == nil || r.opt.Getenv("ALMA_NODE_REC_NATIVE_GIVEUP") != "1"
}
