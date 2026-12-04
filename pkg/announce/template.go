package announce

import "strings"

// RenderTemplate 把模板中的 {{KEY}} 占位符替换成对应值，未知占位符保持原样。
func RenderTemplate(template string, values map[string]string) string {
	result := template
	for key, value := range values {
		result = strings.ReplaceAll(result, "{{"+key+"}}", value)
	}
	return result
}

// templateValues 组装标题模板的占位符取值。
func (o Options) templateValues() map[string]string {
	return map[string]string{
		"VERSION":      o.Version,
		"PREVIOUS_TAG": o.PreviousTag,
		"REPOSLUG":     o.Owner + "/" + o.Repo,
	}
}
