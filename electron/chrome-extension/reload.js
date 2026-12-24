// Alma opens this page, behind the others, in an extension from before 2.0,
// which can't be told to reload: the folder has the new version by then, and
// the reload reads it. The page goes with the old one.
chrome.runtime.reload();
