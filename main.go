package main

import (
	"bufio"
	"database/sql"
	"encoding/csv"
	"fmt"
	"log"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/lib/pq"
	_ "github.com/lib/pq"
	"github.com/olekukonko/tablewriter"
)

var lastResult []map[string]string

func main() {
	printIntro()
	connStr := promptForConnection()
	db, err := sql.Open("postgres", connStr)
	if err != nil {
		log.Fatalf("❌ Failed to connect: %v\n", err)
	}
	defer db.Close()

	reader := bufio.NewReader(os.Stdin)
	replLoop(db, reader)
}

func printIntro() {
	fmt.Println("🔌 PostgreSQL Connection Setup")
	fmt.Println("1. Enter full connection URI")
	fmt.Println("2. Enter individual values")
}

func replLoop(db *sql.DB, reader *bufio.Reader) {
	for {
		fmt.Printf("db > ")
		input, _ := reader.ReadString('\n')
		input = strings.TrimSpace(input)
		if input == ".exit" {
			fmt.Println("👋 Bye!")
			break
		} else if input == ".tables" {
			listTables(db)
		} else if strings.HasPrefix(input, ".query ") {
			runQuery(db, input[7:])
		} else if strings.HasPrefix(input, ".queryp ") {
			queryWithParams(db, input[8:])
		} else if strings.HasPrefix(input, ".export ") {
			exportCSV(input[8:])
		} else if strings.HasPrefix(input, ".describe ") {
			describeTable(db, input[10:])
		} else if strings.HasPrefix(input, ".count ") {
			countRows(db, input[8:])
		} else if input == ".help" {
			showHelp()
		} else if input == ".clear" {
			clearScreen()
		} else {
			fmt.Println("❓ Unknown command. Use .help")
		}
	}
}

func promptForConnection() string {
	reader := bufio.NewReader(os.Stdin)

	fmt.Print("Choose [1/2]: ")
	choice, _ := reader.ReadString('\n')
	choice = strings.TrimSpace(choice)

	var uri string
	if choice == "1" {
		fmt.Print("Enter PostgreSQL connection URI: ")
		uri, _ = reader.ReadString('\n')
		uri = strings.TrimSpace(uri)
	} else {
		fmt.Print("User: ")
		user, _ := reader.ReadString('\n')
		fmt.Print("Password: ")
		password, _ := reader.ReadString('\n') // optionally mask
		fmt.Print("Host: ")
		host, _ := reader.ReadString('\n')
		fmt.Print("Port (default 5432): ")
		port, _ := reader.ReadString('\n')
		fmt.Print("Database: ")
		db, _ := reader.ReadString('\n')

		// Trim values
		user = strings.TrimSpace(user)
		password = strings.TrimSpace(password)
		host = strings.TrimSpace(host)
		port = strings.TrimSpace(port)
		db = strings.TrimSpace(db)

		if port == "" {
			port = "5432"
		}

		uri = fmt.Sprintf("postgres://%s:%s@%s:%s/%s", user, url.QueryEscape(password), host, port, db)
	}

	return uri
}

func listTables(db *sql.DB) {
	rows, err := db.Query(`
        SELECT table_name
        FROM information_schema.tables
        WHERE table_schema = 'public'
        ORDER BY table_name;
    `)
	if err != nil {
		fmt.Printf("❌ Error listing tables: %v\n", err)
		return
	}
	defer rows.Close()

	fmt.Println("📁 Tables:")
	for rows.Next() {
		var tableName string
		if err := rows.Scan(&tableName); err == nil {
			fmt.Printf(" - %s\n", tableName)
		}
	}
}

func runQuery(db *sql.DB, query string) {
	rows, err := db.Query(query)
	if err != nil {
		fmt.Printf("❌ Query error: %v\n", err)
		return
	}
	defer rows.Close()
	renderQueryResults(rows)
}

func renderQueryResults(rows *sql.Rows) []map[string]string {
	columns, _ := rows.Columns()
	values := make([]interface{}, len(columns))
	valuePtrs := make([]interface{}, len(columns))

	var result []map[string]string

	tableWriter := tablewriter.NewWriter(os.Stdout)
	tableWriter.Header(columns)

	for rows.Next() {
		for i := range values {
			valuePtrs[i] = &values[i]
		}
		rows.Scan(valuePtrs...)

		rowMap := map[string]string{}
		rowSlice := make([]string, len(columns))
		for i, val := range values {
			var v string
			if b, ok := val.([]byte); ok {
				v = string(b)
			} else if val == nil {
				v = "NULL"
			} else {
				v = fmt.Sprintf("%v", val)
			}
			rowMap[columns[i]] = v
			rowSlice[i] = v
		}

		result = append(result, rowMap)
		tableWriter.Append(rowSlice)
	}

	tableWriter.Render()
	lastResult = result
	return result
}

func queryWithParams(db *sql.DB, query string) []map[string]string {
	re := regexp.MustCompile(`\$([0-9]+)`)
	matches := re.FindAllStringSubmatch(query, -1)

	paramCount := 0
	for _, m := range matches {
		idx, _ := strconv.Atoi(m[1])
		if idx > paramCount {
			paramCount = idx
		}
	}

	var args []interface{}
	reader := bufio.NewReader(os.Stdin)
	for i := 1; i <= paramCount; i++ {
		fmt.Printf("Enter value for $%d: ", i)
		val, _ := reader.ReadString('\n')
		args = append(args, strings.TrimSpace(val))
	}

	rows, err := db.Query(query, args...)
	if err != nil {
		fmt.Printf("❌ Query error: %v\n", err)
		return nil
	}
	defer rows.Close()

	return renderQueryResults(rows)
}

func describeTable(db *sql.DB, table string) {
	query := `
        SELECT column_name, data_type, is_nullable, column_default
        FROM information_schema.columns
        WHERE table_name = $1
        ORDER BY ordinal_position;
    `
	rows, err := db.Query(query, table)
	if err != nil {
		fmt.Printf("❌ Error: %v\n", err)
		return
	}
	defer rows.Close()

	tableWriter := tablewriter.NewWriter(os.Stdout)
	tableWriter.Header([]string{"Column", "Type", "Nullable", "Default"})

	for rows.Next() {
		var col, dtype, nullable, def sql.NullString
		if err := rows.Scan(&col, &dtype, &nullable, &def); err == nil {
			tableWriter.Append([]string{col.String, dtype.String, nullable.String, def.String})
		}
	}

	tableWriter.Render()
}

func exportCSV(filename string) {
	if len(lastResult) == 0 {
		fmt.Println("⚠️  No result to export.")
		return
	}

	file, err := os.Create(filename)
	if err != nil {
		fmt.Printf("❌ Error creating file: %v\n", err)
		return
	}
	defer file.Close()

	writer := csv.NewWriter(file)
	defer writer.Flush()

	// Write headers
	var headers []string
	for k := range lastResult[0] {
		headers = append(headers, k)
	}
	writer.Write(headers)

	// Write rows
	for _, row := range lastResult {
		var record []string
		for _, h := range headers {
			record = append(record, row[h])
		}
		writer.Write(record)
	}

	fmt.Printf("✅ Exported to %s\n", filename)
}

func countRows(db *sql.DB, table string) {
	query := fmt.Sprintf(`SELECT COUNT(*) FROM %s;`, pq.QuoteIdentifier(table))
	var count int
	err := db.QueryRow(query).Scan(&count)
	if err != nil {
		fmt.Printf("❌ Error: %v\n", err)
		return
	}
	fmt.Printf("📊 Count: %d\n", count)
}

func clearScreen() {
	fmt.Print("\033[H\033[2J") // ANSI escape code
}

func showHelp() {
	fmt.Println(`
🛠️ Available REPL Commands:
.tables             - List all tables
.count <table>      - Count rows in a table
.export <file.csv>  - Export last result to CSV
.describe <table>   - Describe a table's structure
.query <sql>        - Execute SQL query
.queryp <sql>       - Execute SQL query with parameters
.exit               - Exit
.clear              - Clear the console screen
.help               - Show this help
    `)
}
