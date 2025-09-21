package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/joho/godotenv"
)

type Book struct {
	Id     int    `json:"id"`
	Title  string `json:"title"`
	Author string `json:"author"`
	Year   int    `json:"year"`
}

var db *pgx.Conn

func main() {
	err := godotenv.Load()
	if err != nil {
		log.Fatal("Error loading .env file")
	}
	
	connStr := os.Getenv("DATA_BASE")
	db, err = pgx.Connect(context.Background(), connStr)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close(context.Background())

	http.HandleFunc("/books", booksHandler)
	http.HandleFunc("/books/", bookHandler)

	fmt.Println("Server started at :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))

}

func booksHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		getBooksHandler(w, r)
	case "POST":
		createBookHandler(w, r)
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func bookHandler(w http.ResponseWriter, r *http.Request) {
	strId := strings.TrimPrefix(r.URL.Path, "/books/")
	id, err := strconv.Atoi(strId)
	if err != nil {
		http.Error(w, "Invalid ID", http.StatusBadRequest)
		return
	}

	switch r.Method {
	case http.MethodGet:
		getBookHandler(w, r, id)
	case http.MethodPatch:
		updateBookPatchHandler(w, r, id)
	case http.MethodPut:
		updateBookPutHandler(w, r, id)
	case http.MethodDelete:
		deleteBookHandler(w, r, id)
	default:
		http.Error(w, "Method not Allowed", http.StatusMethodNotAllowed)
	}
}

func getBooksHandler(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(r.Context(), "SELECT id, title, author, year FROM books")
	if err != nil {
		http.Error(w, "Error to fetch books", http.StatusInternalServerError)
	}
	defer rows.Close()

	var books []Book
	for rows.Next() {
		var b Book
		rows.Scan(&b.Id, &b.Title, &b.Author, &b.Year)
		books = append(books, b)
	}

	json.NewEncoder(w).Encode(books)
}

func createBookHandler(w http.ResponseWriter, r *http.Request) {
	var book Book

	if err := json.NewDecoder(r.Body).Decode(&book); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
	}

	query := `INSERT INTO books (title, author, year) VALUES ($1, $2, $3) RETURNING id`
	err := db.QueryRow(r.Context(), query, book.Title, book.Author, book.Year).Scan(&book.Id)
	if err != nil {
		http.Error(w, "Falied to insert", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(book)
}

func getBookHandler(w http.ResponseWriter, r *http.Request, id int) {
	var b Book
	query := `SELECT id, title, author, year FROM books WHERE id=$1`
	err := db.QueryRow(r.Context(), query, id).Scan(&b.Id, &b.Title, &b.Author, &b.Year)
	if err == sql.ErrNoRows {
		http.Error(w, "Book not found", http.StatusNotFound)
		return
	} else if err != nil {
		http.Error(w, "Error feching book", http.StatusInternalServerError)
		return
	}

	json.NewEncoder(w).Encode(b)
}

func updateBookPutHandler(w http.ResponseWriter, r *http.Request, id int) {
	var b Book
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	query := `UPDATE books SET title=$1, author=$2, year=$3 WHERE id=$4`
	_, err := db.Exec(r.Context(), query, b.Title, b.Author, b.Year, id)
	if err != nil {
		http.Error(w, "Failed to Update", http.StatusInternalServerError)
	}

	b.Id = id
	json.NewEncoder(w).Encode(&b)
}

func deleteBookHandler(w http.ResponseWriter, r *http.Request, id int) {
	query := `DELETE FROM books WHERE id=$1`
	_, err := db.Exec(r.Context(), query, id)
	if err != nil {
		http.Error(w, "Failed to Delete", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func updateBookPatchHandler(w http.ResponseWriter, r *http.Request, id int) {
	var updates map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&updates); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	if len(updates) == 0 {
		http.Error(w, "No fields to update", http.StatusBadRequest)
		return
	}

	var setClauses []string
	arg := []interface{}{}
	i := 1

	for field, value := range updates {
		switch field {
		case "author", "title":
			s, ok := value.(string)
			if !ok {
				http.Error(w, fmt.Sprintf("%s must be a string", field), http.StatusBadRequest)
				return
			}
			setClauses = append(setClauses, fmt.Sprintf("%s=$%d", field, i))
			arg = append(arg, s)
			i++
		case "year":
			switch v := value.(type) {
			case float64:
				setClauses = append(setClauses, fmt.Sprintf("%s=$%d", field, i))
				arg = append(arg, int(v))
				i++
			case string:
				yi, err := strconv.Atoi(v)
				if err != nil {
					http.Error(w, "year must be a number", http.StatusBadRequest)
					return
				}
				setClauses = append(setClauses, fmt.Sprintf("%s=$%d", field, i))
				arg = append(arg, yi)
				i++
			default:
				http.Error(w, "year must be a number", http.StatusBadRequest)
				return
			}
		default:
		}
	}

	if len(setClauses) == 0 {
		http.Error(w, "No valid fields provided", http.StatusBadRequest)
		return
	}

	query := fmt.Sprintf("UPDATE books SET %s WHERE id=$%d RETURNING id, title, author, year",
		strings.Join(setClauses, ", "), i)
	arg = append(arg, id)

	var b Book
	err := db.QueryRow(r.Context(), query, arg...).Scan(&b.Id, &b.Title, &b.Author, &b.Year)
	if err == sql.ErrNoRows {
		http.Error(w, "Book not found", http.StatusNotFound)
		return
	} else if err != nil {
		http.Error(w, "Failed to uptade", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(b)
}
