// Command custom shows the command line feature of flam: writing your own
// commands, providing them in the command group, listing them with the
// built-in help command, selecting one with the arguments of the command
// line, and what happens when no command, or an unknown one, is named.
//
// Run it from the root of the repository:
//
//	go run ./examples/command/custom
//
// It needs no external service. Rather than reading the arguments of the
// program, each step sets the command line in the configuration, at
// command.ArgsConfigPath, and runs a new application with it, so that one
// run of the example shows every case. Remove that value and the very same
// program reads os.Args instead, as a real program does:
//
//	go run ./examples/command/custom greet Ann
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/command"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// greetCommand is a command of the application: any type implementing
// flam.ICommand (Name, Description and Run) and provided in the
// command.CommandGroup container group is a command the command line can
// run, alongside the ready-made ones, such as migrate.
//
// A command is built by a provider, so it may take any value of the
// container: this one takes the configuration, to read the name of the
// application it greets from.
type greetCommand struct {
	appName string
}

// compile time check that greetCommand implements flam.ICommand
var _ flam.ICommand = greetCommand{}

// newGreetCommand is the provider of the greet command. Its parameters are
// taken from the container; its result is added to the command group, as
// main provides it with dig.Group(command.CommandGroup).
func newGreetCommand(cfg flam.IConfig) flam.ICommand {
	return greetCommand{appName: cfg.String("example.name", "app")}
}

// Name is the first argument of the command line selecting the command. It
// must be unique, non-empty, hold no white space and not start with a dash,
// or the runner of the commands fails to be created.
func (greetCommand) Name() string {
	return "greet"
}

// Description is the one line description listed by the help command.
func (greetCommand) Description() string {
	return "greet someone: greet <name> [--shout]"
}

// Run runs the command with the arguments following its name. It writes to
// out, never directly to the standard output, so that the application
// decides where the output goes (see command.OutputName below). An error
// returned here is the error of the run of the application.
func (c greetCommand) Run(_ context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("greet needs a name")
	}
	text := fmt.Sprintf("hello %s, from %s", args[0], c.appName)
	if len(args) > 1 && args[1] == "--shout" {
		text = strings.ToUpper(text) + "!"
	}
	_, err := fmt.Fprintln(out, text)
	return err
}

// countdownCommand is a long running command. The context given to Run is
// cancelled on an interrupt (Ctrl-C) or a SIGTERM signal, unless
// command.SignalsConfigPath holds false, so a long command checks it to
// stop early and cleanly.
type countdownCommand struct{}

// compile time check that countdownCommand implements flam.ICommand
var _ flam.ICommand = countdownCommand{}

func (countdownCommand) Name() string        { return "countdown" }
func (countdownCommand) Description() string { return "count down from 3, stopping on Ctrl-C" }

func (countdownCommand) Run(ctx context.Context, _ []string, out io.Writer) error {
	for i := 3; i > 0; i-- {
		// A real command would wait or work here; checking the context
		// between the steps is what makes it stop on a signal.
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(out, "%d... ", i); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(out, "liftoff")
	return err
}

// server stands for the long running processes of the application, such as
// its REST or gRPC servers, run by the watchdog bundle when the application
// runs. It is here to show that naming a command keeps them from running:
// "app migrate" must migrate and end, not start the servers.
type server struct{}

func (server) Id() string      { return "server" }
func (server) IsRunning() bool { return false }
func (server) Close() error    { return nil }

// Run would serve until closed; this one returns at once, so that the
// application, which runs until its processes end, ends too.
func (server) Run(context.Context) error {
	fmt.Println("   (no command named: the server process runs, as usual)")
	return nil
}

// run creates an application whose command line is args, registers the
// command and watchdog bundles and the commands, runs it, and closes it.
// When output is not nil, the commands write to it instead of the standard
// output.
func run(args []string, output io.Writer) error {
	// The equivalent YAML of this configuration is:
	//
	//	example:
	//	  name: flam-example
	//	flam:
	//	  command:
	//	    args: [greet, Ann]   # the command line; os.Args when unset
	//	    signals: true        # cancel the context of the command on a signal
	//	  watchdog:
	//	    signals: false       # the example ends on its own
	//
	// The keys can be whole dotted paths, such as command.ArgsConfigPath:
	// the application expands them into nested bags.
	a := app.New(container.Bag{
		"example.name":             "flam-example",
		command.ArgsConfigPath:     args,
		command.SignalsConfigPath:  true,
		watchdog.SignalsConfigPath: false,
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The command bundle reads the command line once, and, when the
	// application runs, runs the command it names, in place of the long
	// running processes: when a command is named, it stores false at
	// watchdog.RunConfigPath while booting, so that the watchdog bundle
	// runs no process, whatever the order the two bundles are registered.
	for _, b := range []flam.IBundle{command.NewBundle(), watchdog.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	// The commands are provided in the command group: the runner takes
	// every flam.ICommand of the group. They are only built when the
	// command line names a command.
	if err := a.Provide(newGreetCommand, dig.Group(command.CommandGroup)); err != nil {
		return err
	}
	if err := a.Provide(func() flam.ICommand { return countdownCommand{} }, dig.Group(command.CommandGroup)); err != nil {
		return err
	}

	// The process of the watchdog, run only when no command is named.
	if err := a.Provide(func() flam.IWatchdogProcess { return server{} }, dig.Group(watchdog.ProcessGroup)); err != nil {
		return err
	}

	// The commands write to the io.Writer named command.OutputName in the
	// container, or to the standard output when there is none, such as to
	// capture their output in a test.
	if output != nil {
		if err := a.Provide(func() io.Writer { return output }, dig.Name(command.OutputName)); err != nil {
			return err
		}
	}

	return a.Run()
}

func main() {
	// 1. help lists the commands, the built-in help included, with their
	// description, sorted by name.
	fmt.Println("1. $ app help")
	if err := run([]string{command.HelpCommand}, nil); err != nil {
		log.Fatal(err)
	}

	// 2. help followed by a name describes that command.
	fmt.Println("\n2. $ app help greet")
	if err := run([]string{command.HelpCommand, "greet"}, nil); err != nil {
		log.Fatal(err)
	}

	// 3. The first argument names the command, the others are its own.
	fmt.Println("\n3. $ app greet Ann --shout")
	if err := run([]string{"greet", "Ann", "--shout"}, nil); err != nil {
		log.Fatal(err)
	}

	// 4. The output of the command captured through command.OutputName.
	fmt.Println("\n4. $ app countdown   (output captured in a buffer)")
	var buf bytes.Buffer
	if err := run([]string{"countdown"}, &buf); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("   captured: %q\n", buf.String())

	// 5. The error of a command is the error of the run, wrapped with the
	// name of the command.
	fmt.Println("\n5. $ app greet   (no name)")
	if err := run([]string{"greet"}, nil); err != nil {
		fmt.Println("   the run fails:", err)
	}

	// 6. An unknown name fails with command.ErrUnknownCommand, whose
	// context lists the available commands.
	fmt.Println("\n6. $ app deploy")
	if err := run([]string{"deploy"}, nil); errors.Is(err, command.ErrUnknownCommand) {
		fmt.Println("   the run fails:", err)
		// Each layer, the application, the container and the command
		// runner, wraps the error in a *flam.Error holding its own context
		// fields, errors.As finding only the outermost one.
		// flam.ErrorContext merges the context fields of the whole chain,
		// the outer errors winning, so that the field set by the runner
		// is read without walking the chain.
		if names, ok := flam.ErrorContext(err)[command.ErrorFieldCommands]; ok {
			fmt.Println("   available commands:", names)
		}
	}

	// 7. Without argument, or when the first argument is a flag, no command
	// is named: the application runs as usual, its processes included.
	fmt.Println("\n7. $ app")
	if err := run([]string{}, nil); err != nil {
		log.Fatal(err)
	}
	fmt.Println("\n8. $ app --verbose")
	if err := run([]string{"--verbose"}, nil); err != nil {
		log.Fatal(err)
	}
}
