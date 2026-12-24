package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/mikelorant/shellshot/internal/edit"
	"github.com/mikelorant/shellshot/internal/render/theme"
	"github.com/spf13/cobra"
)

type editFlags struct {
	output   string
	graphics string
	theme    string
	fps      int
}

func newEditCmd() *cobra.Command {
	var f editFlags
	cmd := &cobra.Command{
		Use:   "edit <file.shot>",
		Short: "Interactively trim, hide, split, and rename spans in a recording",
		Long: "Open a .shot recording in the interactive terminal editor. Edits are\n" +
			"non-destructive: non-SPAN events and unrelated metadata are copied\n" +
			"verbatim on atomic save (Ctrl+S). By default, saving overwrites the\n" +
			"input file in place; pass -o to write elsewhere.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runEdit(cmd, args[0], f)
		},
	}
	fl := cmd.Flags()
	fl.StringVarP(&f.output, "output", "o", "", "output .shot path (default: overwrite input atomically)")
	fl.StringVar(&f.graphics, "graphics", "auto", "preview graphics mode (auto|kitty|halfblock|text)")
	fl.StringVar(&f.theme, "theme", "", "built-in theme name ("+strings.Join(theme.Names(), ", ")+") or a theme JSON file (default: "+theme.Default().Name+")")
	fl.IntVar(&f.fps, "fps", 30, "preview and playback frame rate")
	return cmd
}

func runEdit(cmd *cobra.Command, path string, f editFlags) error {
	mode, err := edit.ParseGraphicsMode(f.graphics)
	if err != nil {
		return fmt.Errorf("edit: %w", err)
	}
	if err := validateFPS(f.fps); err != nil {
		return fmt.Errorf("edit: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("edit: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("edit: %s is a directory", path)
	}
	if f.theme != "" {
		if _, err := resolveTheme(f.theme); err != nil {
			return fmt.Errorf("edit: %w", err)
		}
	}

	opts := edit.Options{
		SrcPath:   path,
		OutPath:   f.output,
		Graphics:  mode,
		ThemeName: f.theme,
		FPS:       f.fps,
	}
	if err := edit.Run(cmd.Context(), os.Stdin, cmd.OutOrStdout(), nil, opts); err != nil {
		return fmt.Errorf("edit: %w", err)
	}
	return nil
}
