package file

import (
	"os"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/disk/disks/local"
	"github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/serializers/json"
)

// bundleId is the id of the bundle returned by [NewBundle].
const bundleId = "flam.log.streams.file"

// Configuration paths of the values taken by the fields missing from a
// stream configuration.
const (
	// DefaultLevelConfigPath is the path of the default of
	// [ConfigFieldLevel], "info" unless changed.
	DefaultLevelConfigPath = log.StreamDefaultsConfigPath + ".file.level"

	// DefaultSerializerConfigPath is the path of the default of
	// [ConfigFieldSerializer], the serializer of
	// [github.com/cjdias/flam-in-go/pkg/flam/log/serializers/json.Id]
	// unless changed.
	DefaultSerializerConfigPath = log.StreamDefaultsConfigPath + ".file.serializer"

	// DefaultDiskConfigPath is the path of the default of
	// [ConfigFieldDisk], the disk of
	// [github.com/cjdias/flam-in-go/pkg/flam/disk/disks/local.Id] unless
	// changed.
	DefaultDiskConfigPath = log.StreamDefaultsConfigPath + ".file.disk"

	// DefaultModeConfigPath is the path of the default of
	// [ConfigFieldMode], "0600" unless changed.
	DefaultModeConfigPath = log.StreamDefaultsConfigPath + ".file.mode"
)

// Driver is the driver name of the file streams, held by the
// [github.com/cjdias/flam-in-go/pkg/flam/factory.ConfigFieldDriver] field
// of their configuration.
const Driver = "flam.log.streams.driver.file"

// Fields of a file stream configuration.
const (
	// ConfigFieldLevel is the field holding the least severe level the
	// stream keeps, a whole number, a [flam.LogLevel] included, or a level
	// name such as "info", as [flam.LogLevel] From reads it.
	ConfigFieldLevel = "level"

	// ConfigFieldChannels is the field holding the list of the channels
	// the stream listens to, "*" listening to all of them. It defaults to
	// none: the stream then keeps only the broadcast entries.
	ConfigFieldChannels = "channels"

	// ConfigFieldSerializer is the field holding the id of the serializer
	// of the stream.
	ConfigFieldSerializer = "serializer"

	// ConfigFieldDisk is the field holding the id of the disk of the file.
	ConfigFieldDisk = "disk"

	// ConfigFieldPath is the required field holding the path of the file
	// on its disk.
	ConfigFieldPath = "path"

	// ConfigFieldMode is the field holding the permission bits the file is
	// created with, when missing, an [os.FileMode], an int, such as 0o640,
	// or a string of octal digits, such as "0640", of permission bits
	// only. The umask of the process applies.
	ConfigFieldMode = "mode"
)

// Context fields of the [*flam.Error] values returned by the creator.
const (
	// ErrorFieldID holds the id of the stream.
	ErrorFieldID = "id"

	// ErrorFieldField holds the name of an invalid configuration field.
	ErrorFieldField = "field"

	// ErrorFieldSerializer holds the id of the serializer of the stream.
	ErrorFieldSerializer = "serializer"

	// ErrorFieldDisk holds the id of the disk of the file.
	ErrorFieldDisk = "disk"

	// ErrorFieldPath holds the path of the file.
	ErrorFieldPath = "path"
)

// Defaults of the fields of a stream configuration.
const (
	defaultLevel      = flam.LogInfo
	defaultSerializer = json.Id
	defaultDisk       = local.Id
	defaultMode       = os.FileMode(0o600)
)
