package cmd

import (
	"fmt"
	"strings"

	"github.com/jefflaplante/vesta/internal/api"
	"github.com/spf13/cobra"
)

var readCmd = &cobra.Command{
	Use:   "read",
	Short: "Read the current board state",
	Long:  `Read and display the current message on your Vestaboard.`,
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		// The board the config names: in fake mode the file, never the
		// network.
		client, err := api.NewBoard(cfg, cfg.StateDir())
		if err != nil {
			return err
		}

		// Read from board
		layout, err := client.Read()
		if err != nil {
			return err
		}

		if jsonFlag {
			if !readDecode {
				return printResult(cmd, map[string]any{"device": cfg.Device, "cells": layout})
			}
			// Text `send` reads back the same way, a string per row.
			rows := api.CellsRows(layout, cfg.Device)
			return printResult(cmd, map[string]any{
				"device": cfg.Device, "rows": rows,
				"text": strings.TrimRight(strings.Join(rows, "\n"), "\n"),
			})
		}
		fmt.Fprintln(cmd.OutOrStdout(), api.DisplayBoard(layout))
		return nil
	},
}

var readDecode bool

func init() {
	readCmd.Flags().BoolVar(&readDecode, "decode", false, "with --json, print the rows as text and not as codes")
	rootCmd.AddCommand(readCmd)
}
