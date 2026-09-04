package discovery

// Evidence is what GatherEvidence collects about one installed application
// for Classify to reason about — the "evidence-based" alternative to
// matching app names against a fixed signature list (SRS §2.2b "genius
// discovery"; TRD §3.3's bundled-artifact/local-API/hostname evidence
// types). This first pass uses installer metadata (name, publisher, binary
// fingerprint); process-based and network-based evidence can be added as
// additional fields later without changing this shape's consumers.
type Evidence struct {
	Fingerprint string
	Name        string
	Publisher   string
	Path        string
}

// GatherEvidence fingerprints every installed app with a resolvable
// executable path. Apps without one (e.g. Store apps with no registry
// InstallLocation) are silently omitted — there is no honest fingerprint to
// report for them, so they're left for a future evidence type rather than
// guessed at.
func GatherEvidence(apps []AppInfo) []Evidence {
	var evidence []Evidence
	for _, a := range apps {
		if a.Path == "" {
			continue
		}
		fp, err := Fingerprint(a.Path)
		if err != nil {
			continue
		}
		evidence = append(evidence, Evidence{
			Fingerprint: fp,
			Name:        a.Name,
			Publisher:   a.Publisher,
			Path:        a.Path,
		})
	}
	return evidence
}
