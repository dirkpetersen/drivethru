package drive

// pickLetter returns the first free drive letter from T down to D, then from
// Z down to U ("" when all are taken). Bit 0 of used is A, as in Windows.
func pickLetter(used uint32) string {
	for _, l := range "TSRQPONMLKJIHGFEDZYXWVU" {
		if used&(1<<(l-'A')) == 0 {
			return string(l)
		}
	}
	return ""
}
