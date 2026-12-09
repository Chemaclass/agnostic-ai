package emit

func ReferenceFormsFor(target string) map[string]string {
	return declarationsFor(target).ReferenceForms
}
