package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var pool *pgxpool.Pool

type customerResponse struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Phone string `json:"phone"`
}

type createCustomerRequest struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
}

type setMealRequest struct {
	CustomerID int64  `json:"customer_id"`
	Date       string `json:"date"`
	MealType   string `json:"meal_type"`
	Status     string `json:"status"`
}

type mealResponse struct {
	CustomerID int64  `json:"customer_id"`
	Date       string `json:"date"`
	MealType   string `json:"meal_type"`
	Status     string `json:"status"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)

}

func healthz(w http.ResponseWriter, r *http.Request) {
	fmt.Fprint(w, "ok")
}

func ping(w http.ResponseWriter, r *http.Request) {
	fmt.Fprint(w, "pong")
}

func greet(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name is required"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Hello, " + name})

}

func listCustomers(w http.ResponseWriter, r *http.Request) {
	rows, err := pool.Query(r.Context(), "SELECT id,name,phone FROM customers ORDER BY id ")
	if err != nil {
		log.Println("list customers: ", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	defer rows.Close()

	customers := []customerResponse{}
	for rows.Next() {
		var c customerResponse
		if err := rows.Scan(&c.ID, &c.Name, &c.Phone); err != nil {
			log.Println("scan customer:", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
			return
		}
		customers = append(customers, c)
	}

	if err := rows.Err(); err != nil {
		log.Println("iterate customer: ", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusOK, customers)

}

func customerByID(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	var res customerResponse

	err = pool.QueryRow(r.Context(), "SELECT id,name,phone FROM customers WHERE id = $1", id).Scan(&res.ID, &res.Name, &res.Phone)

	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "customer not found"})
		return
	}
	if err != nil {
		log.Println("get customer:", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusOK, res)

}

func createCustomer(w http.ResponseWriter, r *http.Request) {
	var input createCustomerRequest
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}

	if input.Name == "" || input.Phone == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name and phone required"})
		return
	}
	var id int64
	err := pool.QueryRow(r.Context(), "INSERT INTO customers (name, phone) VALUES ($1,$2) RETURNING id", input.Name, input.Phone).Scan(&id)
	if err != nil {
		log.Println("insert customer: ", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}

	writeJSON(w, http.StatusCreated, customerResponse{
		ID:    id,
		Name:  input.Name,
		Phone: input.Phone,
	})

}

func setMeal(w http.ResponseWriter, r *http.Request) {
	var input setMealRequest
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	parsedDate, err := time.Parse("2006-01-02", input.Date)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "date must be YYYY-MM-DD"})
		return
	}

	if input.CustomerID <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "customer_id is required"})
		return
	}

	if input.MealType != "lunch" && input.MealType != "dinner" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "meal_type must be lunch or dinner"})
		return
	}

	if input.Status != "served" && input.Status != "skipped" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "status must be served or skipped"})
		return
	}

	_, err = pool.Exec(r.Context(), `INSERT INTO meal_logs (customer_id, meal_date,meal_type,status) VALUES ($1,$2,$3,$4) ON CONFLICT (customer_id,meal_date,meal_type) DO UPDATE SET status = EXCLUDED.status `, input.CustomerID, parsedDate, input.MealType, input.Status)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "customer does not exist"})
			return
		}
		log.Println("set meal:", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusOK, mealResponse{
		CustomerID: input.CustomerID,
		Date:       parsedDate.Format("2026-01-02"),
		MealType:   input.MealType,
		Status:     input.Status,
	})

}

func main() {
	var err error
	connString := "postgres://messbook:secret@localhost:5432/messbook"
	pool, err = pgxpool.New(context.Background(), connString)
	if err != nil {
		log.Println("cannot create pool: ", err)
	}
	defer pool.Close()
	if err := pool.Ping(context.Background()); err != nil {
		log.Println("cannot reach database: ", err)
	}

	http.HandleFunc("GET /healthz", healthz)
	http.HandleFunc("GET /ping", ping)
	http.HandleFunc("GET /greet", greet)
	http.HandleFunc("GET /customers/{id}", customerByID)
	http.HandleFunc("POST /customers", createCustomer)
	http.HandleFunc("GET /customers", listCustomers)
	log.Println("listening on http://localhost:8080")
	if err := http.ListenAndServe(":8080", nil); err != nil {
		log.Println("server error: ", err)
	}
}
