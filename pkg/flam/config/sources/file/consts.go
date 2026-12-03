package file

import (
	"github.com/cjdias/flam-in-go/pkg/flam/config"
	"github.com/cjdias/flam-in-go/pkg/flam/disk/disks/local"
)

// bundleId is the id of the bundle returned by [NewBundle].
const bundleId = "flam.config.sources.file"

// Configuration paths of the values taken by the fields missing from a
// source configuration.
const (
	// DefaultPriorityConfigPath is the path of the default of
	// [ConfigFieldPriority], 0 unless changed.
	DefaultPriorityConfigPath = config.SourceDefaultsConfigPath + ".file.priority"

	// DefaultReloadConfigPath is the path of the default of
	// [ConfigFieldReload], true unless changed.
	DefaultReloadConfigPath = config.SourceDefaultsConfigPath + ".file.reload"

	// DefaultDiskConfigPath is the path of the default of
	// [ConfigFieldDisk], the disk of
	// [github.com/cjdias/flam-in-go/pkg/flam/disk/disks/local.Id] unless
	// changed.
	DefaultDiskConfigPath = config.SourceDefaultsConfigPath + ".file.disk"

	// DefaultParserConfigPath is the path of the default of
	// [ConfigFieldParser], empty, so named after the file extension, unless
	// changed.
	DefaultParserConfigPath = config.SourceDefaultsConfigPath + ".file.parser"
)

// Driver is the driver name of the file sources, held by the
// [github.com/cjdias/flam-in-go/pkg/flam/factory.ConfigFieldDriver] field
// of their configuration.
const Driver = "flam.config.sources.driver.file"

// Fields of a file source configuration.
const (
	// ConfigFieldPriority is the field holding the int priority of the
	// source.
	ConfigFieldPriority = "priority"

	// ConfigFieldReload is the field holding the bool telling whether the
	// source is reloaded: when false, the source does not implement
	// [github.com/cjdias/flam-in-go/pkg/flam.IConfigReloadableSource], so
	// its values never change.
	ConfigFieldReload = "reload"

	// ConfigFieldDisk is the field holding the id of the disk of the file.
	ConfigFieldDisk = "disk"

	// ConfigFieldPath is the required field holding the path of the file
	// on its disk.
	ConfigFieldPath = "path"

	// ConfigFieldParser is the field holding the id of the parser of the
	// file. When empty, the parser is named after the file extension.
	ConfigFieldParser = "parser"
)

// Context fields of the [*flam.Error] values returned by the creator and
// the sources.
const (
	// ErrorFieldID holds the id of the source.
	ErrorFieldID = "id"

	// ErrorFieldField holds the name of an invalid configuration field.
	ErrorFieldField = "field"

	// ErrorFieldDisk holds the id of the disk of the file.
	ErrorFieldDisk = "disk"

	// ErrorFieldPath holds the path of the file.
	ErrorFieldPath = "path"

	// ErrorFieldParser holds the id of the parser of the file.
	ErrorFieldParser = "parser"
)

// Defaults of the fields of a source configuration.
const (
	defaultPriority = 0
	defaultReload   = true
	defaultDisk     = local.Id
	defaultParser   = ""
)
