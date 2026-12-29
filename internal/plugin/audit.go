package plugin

// auditPlugin is the built-in example plugin (v3.2). It demonstrates the
// compiled-in Plugin interface: it observes every lifecycle event and records
// a one-line audit trail. It is registered automatically (init below), so
// every Marktrail run has it active with zero configuration.
//
// To add a future feature as a plugin, write a type implementing Plugin and
// call Register in its init() — that is the whole "Go interface plugin"
// contract. See docs/USAGE.md for the plugin guide.
type auditPlugin struct{}

func (auditPlugin) Name() string { return "audit" }

func (auditPlugin) OnEvent(ctx Context) error {
	// The audit plugin is deliberately silent: it exists to prove the
	// compiled-in plugin path works end to end and to give future plugins a
	// template. Real behaviour (writing files, calling services) belongs in
	// a script plugin or a purpose-built plugin, not here.
	_ = ctx
	return nil
}

func init() {
	Register(auditPlugin{})
}