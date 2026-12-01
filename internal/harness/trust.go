package harness

// FolderTrust is the list of folders a harness starts in without stopping on
// its trust prompt. A harness with no such prompt has none.
type FolderTrust interface {
	Trusts(home, dir string) (bool, error)
	Trust(home, dir string) error
	Untrust(home, dir string) error
}

// AsksToTrust reports whether the harness stops on its trust prompt when
// started in dir. Settings it cannot read report false, leaving the error to
// TrustWorktree.
func (r Harness) AsksToTrust(home, dir string) bool {
	if r.Trust == nil {
		return false
	}
	trusted, err := r.Trust.Trusts(home, dir)
	return err == nil && !trusted
}

// TrustFolder adds dir to the harness's trusted folders.
func (r Harness) TrustFolder(home, dir string) error {
	if r.Trust == nil {
		return nil
	}
	return r.Trust.Trust(home, dir)
}

// TrustWorktree carries the trust the user gave a repository's root to a
// worktree made from it. A root the user never trusted leaves wt untrusted
// too, so the harness still asks.
func (r Harness) TrustWorktree(home, root, wt string) error {
	if r.Trust == nil {
		return nil
	}
	trusted, err := r.Trust.Trusts(home, root)
	if err != nil || !trusted {
		return err
	}
	return r.Trust.Trust(home, wt)
}

// UntrustWorktree forgets a worktree that is gone.
func (r Harness) UntrustWorktree(home, wt string) error {
	if r.Trust == nil {
		return nil
	}
	return r.Trust.Untrust(home, wt)
}
