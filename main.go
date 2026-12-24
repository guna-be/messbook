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
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	Address string `json:"address"`
}

type createCustomerRequest struct {
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	Address string `json:"address"`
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

type mealBoardRow struct {
	CustomerID int64  `json:"customer_id"`
	Name       string `json:"name"`
	Address    string `json:"address"`
	Breakfast  string `json:"breakfast"`
	Lunch      string `json:"lunch"`
	Dinner     string `json:"dinner"`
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
	rows, err := pool.Query(r.Context(), "SELECT id,name,phone,address FROM customers ORDER BY id ")
	if err != nil {
		log.Println("list customers: ", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	defer rows.Close()

	customers := []customerResponse{}
	for rows.Next() {
		var c customerResponse
		if err := rows.Scan(&c.ID, &c.Name, &c.Phone, &c.Address); err != nil {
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

	err = pool.QueryRow(r.Context(), "SELECT id,name,phone,address FROM customers WHERE id = $1", id).Scan(&res.ID, &res.Name, &res.Phone, &res.Address)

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

	if input.Name == "" || input.Phone == "" || input.Address == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name, phone and address required"})
		return
	}
	var id int64
	err := pool.QueryRow(r.Context(), "INSERT INTO customers (name, phone, address) VALUES ($1,$2,$3) RETURNING id", input.Name, input.Phone, input.Address).Scan(&id)
	if err != nil {
		log.Println("insert customer: ", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}

	writeJSON(w, http.StatusCreated, customerResponse{
		ID:      id,
		Name:    input.Name,
		Phone:   input.Phone,
		Address: input.Address,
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

	if input.MealType != "breakfast" && input.MealType != "lunch" && input.MealType != "dinner" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "meal_type must be breakfast, lunch or dinner"})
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
		Date:       parsedDate.Format("2006-01-02"),
		MealType:   input.MealType,
		Status:     input.Status,
	})

}

func getMeals(w http.ResponseWriter, r *http.Request) {
	dateStr := r.URL.Query().Get("date")
	if dateStr == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "date query parameter required"})
		return
	}
	parsedDate, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "date must be YYYY-MM-DD"})
		return
	}
	rows, err := pool.Query(r.Context(), `
		SELECT
			c.id,
			c.name,
			c.address,
			COALESCE(breakfast.status,'pending') AS breakfast_status,
			COALESCE(lunch.status, 'pending')  AS lunch_status,
			COALESCE(dinner.status, 'pending') AS dinner_status
		FROM customers c
		LEFT JOIN meal_logs breakfast
		  ON breakfast.customer_id = c.id
		  AND breakfast.meal_date = $1
 		  AND breakfast.meal_type = 'breakfast'  
		LEFT JOIN meal_logs lunch
		  ON lunch.customer_id = c.id
		 AND lunch.meal_date = $1
		 AND lunch.meal_type = 'lunch'
		LEFT JOIN meal_logs dinner
		  ON dinner.customer_id = c.id
		 AND dinner.meal_date = $1
		 AND dinner.meal_type = 'dinner'
		ORDER BY c.id
	`, parsedDate)

	if err != nil {
		log.Println("get meals:", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	defer rows.Close()

	board := []mealBoardRow{}
	for rows.Next() {
		var row mealBoardRow
		if err := rows.Scan(&row.CustomerID, &row.Name, &row.Address, &row.Breakfast, &row.Lunch, &row.Dinner); err != nil {
			log.Println("scan meal row:", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
			return
		}
		board = append(board, row)
	}
	if err := rows.Err(); err != nil {
		log.Println("iterate meals:", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusOK, board)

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
	http.HandleFunc("GET /meals", getMeals)
	http.HandleFunc("POST /meals", setMeal)
	log.Println("listening on http://localhost:8080")
	if err := http.ListenAndServe(":8080", nil); err != nil {
		log.Println("server error: ", err)
	}
}
