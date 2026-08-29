// Package file implements the `mmx file` resource.
package file

import (
	"github.com/spf13/cobra"

	"github.com/btwiuse/mmx/mmx/cmd/cmdhelpers"
)

func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "file",
		Short: "File storage (upload, list, delete)",
	}
	cmd.AddCommand(newUploadCmd())
	cmd.AddCommand(newListCmd())
	cmd.AddCommand(newDeleteCmd())
	return cmd
}

func newUploadCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "upload",
		Short: "Upload a file to MiniMax storage",
		Long: `Upload a file to MiniMax storage.

Examples:
  mmx file upload --file doc.pdf
  mmx file upload --file image.png --purpose vision`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("file upload")
		},
	}
	c.Flags().String("file", "", "Local path to the file")
	c.Flags().String("purpose", "retrieval", "File purpose")
	return c
}

func newListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List uploaded files in MiniMax storage",
		Long: `List uploaded files in MiniMax storage.

Examples:
  mmx file list
  mmx file list --output json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("file list")
		},
	}
}

func newDeleteCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "delete",
		Short: "Delete an uploaded file from MiniMax storage",
		Long: `Delete an uploaded file from MiniMax storage.

Examples:
  mmx file delete --file-id 123456789`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdhelpers.Err("file delete")
		},
	}
	c.Flags().String("file-id", "", "ID of the file to delete")
	return c
}
