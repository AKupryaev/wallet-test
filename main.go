package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/graphql-go/graphql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type server struct{ db *sql.DB }

type transaction struct {
	Amount  float64   `json:"amount"`
	Created time.Time `json:"createdAt"`
}

type account struct {
	ID           int           `json:"id"`
	Currency     string        `json:"currency"`
	Balance      float64       `json:"balance"`
	Available    float64       `json:"available"`
	Transactions []transaction `json:"transactions"`
}

type monthStat struct {
	Month   string  `json:"month"`
	Income  float64 `json:"income"`
	Expense float64 `json:"expense"`
	Count   int     `json:"count"`
}

type user struct {
	Name         string      `json:"name"`
	Accounts     []account   `json:"accounts"`
	MonthlyStats []monthStat `json:"monthlyStats"`
}

type mutationResult struct {
	TransactionID int    `json:"transactionId"`
	Status        string `json:"status"`
}

func main() {
	db, err := sql.Open("pgx", os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		log.Fatal(err)
	}
	if err := migrate(ctx, db); err != nil {
		log.Fatal(err)
	}

	s := &server{db: db}
	api, err := s.schema()
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := db.PingContext(r.Context()); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/graphql", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		var input struct {
			Query     string                 `json:"query"`
			Variables map[string]interface{} `json:"variables"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		result := graphql.Do(graphql.Params{Schema: api, RequestString: input.Query, VariableValues: input.Variables, Context: r.Context()})
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(result); err != nil {
			log.Printf("encode GraphQL response: %v", err)
		}
	})
	port := os.Getenv("PORT")
	if port == "" {
		port = "3917"
	}
	log.Printf("wallet GraphQL API listening on :%s", port)
	log.Fatal((&http.Server{Addr: ":" + port, Handler: mux, ReadHeaderTimeout: 5 * time.Second}).ListenAndServe())
}

func migrate(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock(907319)`); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock(907319)`)
	if _, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	files := []string{}
	err = filepath.WalkDir("migrations", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() && filepath.Ext(path) == ".sql" {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(files)
	for index, file := range files {
		name, err := filepath.Rel("migrations", file)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		legacyName := ""
		if index == 0 {
			legacyName = filepath.Base(file)
		}
		var applied, legacyApplied bool
		if err := conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name=$1), CASE WHEN $2='' THEN false ELSE EXISTS (SELECT 1 FROM schema_migrations WHERE name=$2) END`, name, legacyName).Scan(&applied, &legacyApplied); err != nil {
			return err
		}
		if applied {
			continue
		}
		if legacyApplied {
			if _, err := conn.ExecContext(ctx, `INSERT INTO schema_migrations(name) VALUES($1) ON CONFLICT DO NOTHING`, name); err != nil {
				return err
			}
			continue
		}
		migration, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		for _, statement := range strings.Split(string(migration), ";") {
			if strings.TrimSpace(statement) == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				tx.Rollback()
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(name) VALUES($1)`, name); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func (s *server) schema() (graphql.Schema, error) {
	transactionType := graphql.NewObject(graphql.ObjectConfig{Name: "Transaction", Fields: graphql.Fields{
		"amount": &graphql.Field{Type: graphql.Float}, "createdAt": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return p.Source.(transaction).Created.UTC().Format(time.RFC3339Nano), nil
		}},
	}})
	accountType := graphql.NewObject(graphql.ObjectConfig{Name: "Account", Fields: graphql.Fields{
		"id": &graphql.Field{Type: graphql.Int}, "currency": &graphql.Field{Type: graphql.String}, "balance": &graphql.Field{Type: graphql.Float}, "available": &graphql.Field{Type: graphql.Float}, "transactions": &graphql.Field{Type: graphql.NewList(transactionType)},
	}})
	statType := graphql.NewObject(graphql.ObjectConfig{Name: "MonthlyStat", Fields: graphql.Fields{"month": &graphql.Field{Type: graphql.String}, "income": &graphql.Field{Type: graphql.Float}, "expense": &graphql.Field{Type: graphql.Float}, "count": &graphql.Field{Type: graphql.Int}}})
	userType := graphql.NewObject(graphql.ObjectConfig{Name: "User", Fields: graphql.Fields{"name": &graphql.Field{Type: graphql.String}, "accounts": &graphql.Field{Type: graphql.NewList(accountType)}, "monthlyStats": &graphql.Field{Type: graphql.NewList(statType)}}})
	resultType := graphql.NewObject(graphql.ObjectConfig{Name: "MutationResult", Fields: graphql.Fields{"transactionId": &graphql.Field{Type: graphql.Int}, "status": &graphql.Field{Type: graphql.String}}})
	intArg := graphql.NewNonNull(graphql.Int)
	floatArg := graphql.NewNonNull(graphql.Float)
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"user": &graphql.Field{Type: userType, Args: graphql.FieldConfigArgument{"name": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)}}, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		return s.getUser(p.Context, p.Args["name"].(string))
	}}}})
	mutation := graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: graphql.Fields{
		"deposit": &graphql.Field{Type: resultType, Args: graphql.FieldConfigArgument{"accountId": &graphql.ArgumentConfig{Type: intArg}, "amount": &graphql.ArgumentConfig{Type: floatArg}}, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return s.move(p.Context, 0, p.Args["accountId"].(int), p.Args["amount"].(float64))
		}},
		"withdraw": &graphql.Field{Type: resultType, Args: graphql.FieldConfigArgument{"accountId": &graphql.ArgumentConfig{Type: intArg}, "amount": &graphql.ArgumentConfig{Type: floatArg}}, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return s.move(p.Context, p.Args["accountId"].(int), 0, p.Args["amount"].(float64))
		}},
		"transfer": &graphql.Field{Type: resultType, Args: graphql.FieldConfigArgument{"fromAccountId": &graphql.ArgumentConfig{Type: intArg}, "toAccountId": &graphql.ArgumentConfig{Type: intArg}, "amount": &graphql.ArgumentConfig{Type: floatArg}}, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return s.move(p.Context, p.Args["fromAccountId"].(int), p.Args["toAccountId"].(int), p.Args["amount"].(float64))
		}},
	}})
	return graphql.NewSchema(graphql.SchemaConfig{Query: query, Mutation: mutation})
}

func (s *server) getUser(ctx context.Context, name string) (*user, error) {
	var result user
	err := s.db.QueryRowContext(ctx, `SELECT name FROM users WHERE lower(name)=lower($1) ORDER BY id LIMIT 1`, name).Scan(&result.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT a.id, trim(a.currency), t.amount, t.status::text, t.account_from, t.account_to, t.parent_id, t.created_at FROM accounts a LEFT JOIN transactions t ON (t.account_from=a.id OR t.account_to=a.id) WHERE a.user_id=(SELECT id FROM users WHERE lower(name)=lower($1) ORDER BY id LIMIT 1) ORDER BY a.id, t.created_at DESC`, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	indexes := map[int]int{}
	months := map[string]*monthStat{}
	for rows.Next() {
		var id int
		var currency string
		var amount sql.NullFloat64
		var status sql.NullString
		var from, to, parent sql.NullInt64
		var created sql.NullTime
		if err := rows.Scan(&id, &currency, &amount, &status, &from, &to, &parent, &created); err != nil {
			return nil, err
		}
		idx, ok := indexes[id]
		if !ok {
			idx = len(result.Accounts)
			indexes[id] = idx
			result.Accounts = append(result.Accounts, account{ID: id, Currency: currency, Transactions: []transaction{}})
		}
		if !amount.Valid {
			continue
		}
		a := &result.Accounts[idx]
		cents := int64(math.Round(amount.Float64 * 100))
		if status.String == "COMPLETED" {
			if from.Valid && int(from.Int64) == id {
				a.Balance -= float64(cents) / 100
			}
			if to.Valid && int(to.Int64) == id {
				a.Balance += float64(cents) / 100
			}
			a.Transactions = append(a.Transactions, transaction{Amount: amount.Float64, Created: created.Time})
			month := created.Time.UTC().Format("2006-01")
			stat := months[month]
			if stat == nil {
				stat = &monthStat{Month: month}
				months[month] = stat
			}
			if to.Valid && int(to.Int64) == id {
				stat.Income += amount.Float64
			}
			if from.Valid && int(from.Int64) == id {
				stat.Expense += amount.Float64
			}
			stat.Count++
		} else if status.String == "HELD" && from.Valid && int(from.Int64) == id && !parent.Valid {
			a.Available -= float64(cents) / 100
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range result.Accounts {
		a := &result.Accounts[i]
		a.Balance = round(a.Balance)
		a.Available = round(a.Balance + a.Available)
	}
	for _, v := range months {
		v.Income = round(v.Income)
		v.Expense = round(v.Expense)
		result.MonthlyStats = append(result.MonthlyStats, *v)
	}
	return &result, nil
}

func (s *server) move(ctx context.Context, from, to int, amount float64) (*mutationResult, error) {
	if amount <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) || math.Abs(amount*100-math.Round(amount*100)) > 1e-8 {
		return nil, errors.New("amount must be positive with at most two decimal places")
	}
	if from != 0 && from == to {
		return nil, errors.New("source and destination accounts must differ")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	ids := []int{}
	if from != 0 {
		ids = append(ids, from)
	}
	if to != 0 {
		ids = append(ids, to)
	}
	if len(ids) == 2 && ids[0] > ids[1] {
		ids[0], ids[1] = ids[1], ids[0]
	}
	currencies := map[int]string{}
	for _, id := range ids {
		var currency string
		if err := tx.QueryRowContext(ctx, `SELECT trim(currency) FROM accounts WHERE id=$1 FOR UPDATE`, id).Scan(&currency); err != nil {
			return nil, errors.New("account not found")
		}
		currencies[id] = currency
	}
	if from != 0 {
		var balance float64
		err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(CASE WHEN account_to=$1 THEN amount ELSE -amount END),0) FROM transactions WHERE (account_from=$1 OR account_to=$1) AND status='COMPLETED'`, from).Scan(&balance)
		if err != nil {
			return nil, err
		}
		var held float64
		err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0) FROM transactions WHERE account_from=$1 AND status='HELD' AND parent_id IS NULL`, from).Scan(&held)
		if err != nil {
			return nil, err
		}
		if balance-held+1e-9 < amount {
			return nil, errors.New("insufficient available funds")
		}
	}
	if from != 0 && to != 0 && currencies[from] != currencies[to] {
		return nil, errors.New("transfer currencies must match")
	}
	var result mutationResult
	err = tx.QueryRowContext(ctx, `INSERT INTO transactions(account_from,account_to,amount,status,parent_id,created_at) VALUES(NULLIF($1,0),NULLIF($2,0),$3,'COMPLETED',NULL,now()) RETURNING id,status::text`, from, to, amount).Scan(&result.TransactionID, &result.Status)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &result, nil
}

func round(v float64) float64 { return math.Round(v*100) / 100 }
