package newagent

// FocusLabel names the field in focus, as the old table labelled it.
func (m Model) FocusLabel() string {
	if m.focus == fieldStart {
		return "Start"
	}
	return fieldLabels[m.focus]
}
