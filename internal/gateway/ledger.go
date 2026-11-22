package gateway

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"cashcraft/api/pb"
)

type transactionInput struct {
	Amount      int64  `json:"amount_cents"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Date        string `json:"date"`
}

type transactionView struct {
	ID int64 `json:"id"`
	transactionInput
}

func view(t *pb.Transaction) transactionView {
	return transactionView{t.Id, transactionInput{t.AmountCents, t.Category, t.Description, t.Date}}
}

func validDate(date string) bool {
	parsed, err := time.Parse(time.DateOnly, date)
	return err == nil && parsed.Year() >= 1
}

func (t transactionInput) request(user string, id int64) (*pb.TransactionInput, error) {
	if t.Amount <= 0 || strings.TrimSpace(t.Category) == "" || !validDate(t.Date) {
		return nil, bad("positive amount_cents, category and YYYY-MM-DD date required")
	}
	return &pb.TransactionInput{UserId: user, Id: id, AmountCents: t.Amount, Category: t.Category, Description: t.Description, Date: t.Date}, nil
}

func resource(r *http.Request, user string) (*pb.ResourceID, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return nil, bad("transaction id must be a positive integer")
	}
	return &pb.ResourceID{UserId: user, Id: id}, nil
}

func (s *Server) transactions(w http.ResponseWriter, r *http.Request, user string) error {
	list, err := s.ledger.ListTransactions(r.Context(), &pb.User{UserId: user})
	if err != nil {
		return err
	}
	items := make([]transactionView, 0, len(list.Items))
	for _, item := range list.Items {
		items = append(items, view(item))
	}
	writeJSON(w, 200, map[string]any{"items": items})
	return nil
}

func (s *Server) createTransaction(w http.ResponseWriter, r *http.Request, user string) error {
	return s.saveTransaction(w, r, user, 0)
}

func (s *Server) updateTransaction(w http.ResponseWriter, r *http.Request, user string) error {
	key, err := resource(r, user)
	if err != nil {
		return err
	}
	return s.saveTransaction(w, r, user, key.Id)
}

func (s *Server) saveTransaction(w http.ResponseWriter, r *http.Request, user string, id int64) error {
	var input transactionInput
	if err := decode(w, r, &input); err != nil {
		return err
	}
	req, err := input.request(user, id)
	if err != nil {
		return err
	}
	var result *pb.Transaction
	code := http.StatusOK
	if id == 0 {
		result, err = s.ledger.CreateTransaction(r.Context(), req)
		code = http.StatusCreated
	} else {
		result, err = s.ledger.UpdateTransaction(r.Context(), req)
	}
	if err != nil {
		return err
	}
	writeJSON(w, code, view(result))
	return nil
}

func (s *Server) getTransaction(w http.ResponseWriter, r *http.Request, user string) error {
	key, err := resource(r, user)
	if err != nil {
		return err
	}
	result, err := s.ledger.GetTransaction(r.Context(), key)
	if err != nil {
		return err
	}
	writeJSON(w, 200, view(result))
	return nil
}

func (s *Server) deleteTransaction(w http.ResponseWriter, r *http.Request, user string) error {
	key, err := resource(r, user)
	if err != nil {
		return err
	}
	if _, err = s.ledger.DeleteTransaction(r.Context(), key); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type budget struct {
	Category string `json:"category"`
	Limit    int64  `json:"limit_cents"`
}

func (s *Server) budgets(w http.ResponseWriter, r *http.Request, user string) error {
	result, err := s.ledger.ListBudgets(r.Context(), &pb.User{UserId: user})
	if err != nil {
		return err
	}
	items := make([]budget, 0, len(result.Items))
	for _, b := range result.Items {
		items = append(items, budget{b.Category, b.LimitCents})
	}
	writeJSON(w, 200, map[string]any{"items": items})
	return nil
}

func (s *Server) setBudget(w http.ResponseWriter, r *http.Request, user string) error {
	var b budget
	if err := decode(w, r, &b); err != nil {
		return err
	}
	code := http.StatusCreated
	if r.Method == http.MethodPut {
		category := r.PathValue("category")
		if b.Category != "" && b.Category != category {
			return bad("category must match request path")
		}
		b.Category, code = category, http.StatusOK
	}
	if strings.TrimSpace(b.Category) == "" || b.Limit <= 0 {
		return bad("category and positive limit_cents required")
	}
	result, err := s.ledger.SetBudget(r.Context(), &pb.BudgetInput{UserId: user, Category: b.Category, LimitCents: b.Limit})
	if err != nil {
		return err
	}
	writeJSON(w, code, budget{result.Category, result.LimitCents})
	return nil
}

func categoryID(r *http.Request, user string) *pb.CategoryID {
	return &pb.CategoryID{UserId: user, Category: r.PathValue("category")}
}

func (s *Server) getBudget(w http.ResponseWriter, r *http.Request, user string) error {
	result, err := s.ledger.GetBudget(r.Context(), categoryID(r, user))
	if err != nil {
		return err
	}
	writeJSON(w, 200, budget{result.Category, result.LimitCents})
	return nil
}

func (s *Server) deleteBudget(w http.ResponseWriter, r *http.Request, user string) error {
	if _, err := s.ledger.DeleteBudget(r.Context(), categoryID(r, user)); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type categorySummary struct {
	Category string  `json:"category"`
	Spent    int64   `json:"spent_cents"`
	Limit    int64   `json:"limit_cents"`
	Percent  float64 `json:"budget_percent"`
}

func (s *Server) summary(w http.ResponseWriter, r *http.Request, user string) error {
	q := r.URL.Query()
	from, to := q.Get("from"), q.Get("to")
	if !validDate(from) || !validDate(to) || from > to {
		return bad("supply from and to as an inclusive YYYY-MM-DD range")
	}
	result, err := s.ledger.GetReportSummary(r.Context(), &pb.Period{UserId: user, From: from, To: to})
	if err != nil {
		return err
	}
	rows := make([]categorySummary, 0, len(result.Categories))
	for _, c := range result.Categories {
		rows = append(rows, categorySummary{c.Category, c.SpentCents, c.LimitCents, c.BudgetPercent})
	}
	writeJSON(w, 200, map[string]any{"total_cents": result.TotalCents, "categories": rows})
	return nil
}
