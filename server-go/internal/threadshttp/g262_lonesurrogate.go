package threadshttp

import "os"

// G262: GET /api/threads/:id reads a row holding a lone surrogate escape in
// Go. JSON.parse keeps the lone half that jsonx decodes as U+FFFD, but Node
// answers with res.json, which is wellFormedJsonStringify: the half comes
// out as U+FFFD there too, so both servers send the same bytes. The read
// writes no message row (the image pass only answers rows needing no
// rewrite), and what it stores from them (the chronology) is timestamps.
// Every other reader, whose text feeds a prompt, a file or a row write,
// still leaves such a row to Node. Kill switch
// ALMA_NODE_GET_LONE_SURROGATE=1; ALMA_NODE_SURROGATE_PAIRS=1 (G259) also
// leaves it to Node.
func loneSurrogateWellFormedInGo() bool {
	return os.Getenv("ALMA_NODE_GET_LONE_SURROGATE") != "1" && os.Getenv("ALMA_NODE_SURROGATE_PAIRS") != "1"
}
