package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/kcmvp/goat/internal/generator"
	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:   "strsch",
	Short: "strsch is a type-safe SQL builder and ORM generator",
	Long: `strsch generates strictly typed SQL mapping code and schema DDL for your Go structs.
Entity struct tags (db / ddl / comment) are the single source of truth (SSOT).`,
}

var genCmd = &cobra.Command{
	Use:   "gen [dir]",
	Short: "Generate schema mapping code for structs in the specified directory",
	Long: `Parse Go files in the given directory (default is current directory), 
find all Entity structs (implement entity.Entity interface or have a TableName() method), 
and generate strsch_gen.go containing type-safe Attribute/Ref mappings.

Tag contract (fixed, not configurable):
  db:"column_name"       Column name (snake_case)
  ddl:"pk,unique,varchar(32),decimal(10,2),json,blob,nullable,index"
  comment:"a free-text column comment"`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		dir := "."
		if len(args) > 0 {
			dir = args[0]
		}

		models, pkgName, err := generator.ParseModels(dir)
		if err != nil {
			return fmt.Errorf("parse failed: %w", err)
		}

		if len(models) == 0 {
			log.Println("No suitable Entity models found (need entity.Entity or TableName() method)")
			return nil
		}

		if err := generator.GenerateSchema(dir, pkgName, models); err != nil {
			return fmt.Errorf("failed to generate code: %w", err)
		}

		log.Printf("Successfully generated strsch_gen.go in %s\n", dir)
		return nil
	},
}

var (
	dialect   string
	outPath   string
	extraSQL  string
	ssot1Only bool
)

var schemaGroup = &cobra.Command{
	Use:   "schema",
	Short: "Schema DDL utilities (dump)",
}

var schemaDumpCmd = &cobra.Command{
	Use:   "dump [dir]",
	Short: "Dump CREATE TABLE DDL from entity structs + merge extra.sql (SSOT1 + SSOT2)",
	Long: `Load Entity structs from [dir] (default: .), render CREATE TABLE + column index DDL
(SSOT 1 segment, fixed 3-tag contract: db/ddl/comment), then optionally append
business_extra.sql contents verbatim (SSOT 2 segment). Dialect: mysql | postgres | sqlite.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		dir := "."
		if len(args) > 0 {
			dir = args[0]
		}

		d := strings.ToLower(dialect)
		switch d {
		case "mysql", "postgres", "sqlite":
		default:
			return fmt.Errorf("unknown -dialect %q (want mysql|postgres|sqlite)", dialect)
		}

		models, _, err := generator.ParseModels(dir)
		if err != nil {
			return fmt.Errorf("parse failed: %w", err)
		}
		if len(models) == 0 {
			return fmt.Errorf("no Entity models found in %s (need entity.Entity or TableName())", dir)
		}

		sql, err := generator.RenderSchemaDDL(models, d)
		if err != nil {
			return fmt.Errorf("failed to render schema DDL: %w", err)
		}

		if !ssot1Only && extraSQL != "" {
			data, readErr := os.ReadFile(extraSQL)
			if readErr != nil {
				return fmt.Errorf("failed to read -extra-sql %s: %w", extraSQL, readErr)
			}
			var sb strings.Builder
			sb.WriteString(sql)
			sb.WriteString("\n\n-- ============================================================\n")
			sb.WriteString("-- SSOT 2: Business Extra DDL (User-maintained, DO NOT EDIT by tool)\n")
			fmt.Fprintf(&sb, "-- Source: %s\n", extraSQL)
			sb.WriteString("-- ============================================================\n")
			sb.WriteString(strings.TrimRight(string(data), "\n"))
			sb.WriteString("\n")
			sql = sb.String()
		}

		if outPath != "" {
			if writeErr := os.MkdirAll(filepath.Dir(outPath), 0755); writeErr != nil {
				return fmt.Errorf("mkdir %s failed: %w", filepath.Dir(outPath), writeErr)
			}
			if writeErr := os.WriteFile(outPath, []byte(sql), 0644); writeErr != nil {
				return fmt.Errorf("write file %s failed: %w", outPath, writeErr)
			}
			log.Printf("Schema DDL written to %s (%s)\n", outPath, d)
		} else {
			fmt.Print(sql)
		}
		return nil
	},
}

func init() {
	schemaDumpCmd.Flags().StringVarP(&dialect, "dialect", "d", "mysql", "Target SQL dialect: mysql | postgres | sqlite")
	schemaDumpCmd.Flags().StringVarP(&outPath, "out", "o", "", "Output schema.sql path (default: stdout)")
	schemaDumpCmd.Flags().StringVarP(&extraSQL, "extra-sql", "e", "", "Path to business_extra.sql (SSOT 2, appended verbatim)")
	schemaDumpCmd.Flags().BoolVar(&ssot1Only, "ssot1-only", false, "Only output SSOT 1 segment, do not merge extra.sql")

	schemaGroup.AddCommand(schemaDumpCmd)
	rootCmd.AddCommand(genCmd)
	rootCmd.AddCommand(schemaGroup)
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		log.Fatal(err)
	}
}
