package compiler

// Option configures compilation.
type Option func(*compiler)

// WithFileIncludes controls whether include statements may access the filesystem.
// The default is true. When false, only the exact name "stdgates.inc" is allowed,
// and it always uses the built-in definitions without accessing the filesystem.
// CompileFile still reads the source file itself.
func WithFileIncludes(enabled bool) Option {
	return func(c *compiler) {
		c.fileIncludes = enabled
	}
}
