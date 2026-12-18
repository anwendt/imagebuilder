package errors

import "fmt"

// PublishedNameNotApplicable is the terminal error of a provider that does not
// rename published images on promotion (ADR-013), e.g. Azure Compute Gallery
// versions are SemVer already. The core records it as a condition.
func PublishedNameNotApplicable(provider string) error {
	return Terminal(fmt.Errorf("PublishedNameNotApplicable: provider %s keeps the published image name on promotion", provider))
}
