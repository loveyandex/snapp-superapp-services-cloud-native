package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
)

var (
	db              *sql.DB
	kafkaWriter     *kafka.Writer
	ordersTotal     = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "market_orders_total",
			Help: "Total number of market orders",
		},
		[]string{"status"},
	)
)

func init() {
	prometheus.MustRegister(ordersTotal)
}

type Product struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Price       float64 `json:"price"`
	Stock       int     `json:"stock"`
	Category    string  `json:"category"`
}

type Order struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	Items     string    `json:"items"` // JSON string
	TotalAmount float64 `json:"total_amount"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type OrderRequest struct {
	UserID int64              `json:"user_id" binding:"required"`
	Items  []OrderItemRequest `json:"items" binding:"required"`
}

type OrderItemRequest struct {
	ProductID int64 `json:"product_id" binding:"required"`
	Quantity  int   `json:"quantity" binding:"required"`
}

func main() {
	var err error
	
	dbHost := getEnv("DB_HOST", "localhost")
	dbPort := getEnv("DB_PORT", "5432")
	dbUser := getEnv("DB_USER", "postgres")
	dbPassword := getEnv("DB_PASSWORD", "postgres")
	dbName := getEnv("DB_NAME", "snapp_market")
	
	dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
		dbHost, dbPort, dbUser, dbPassword, dbName)
	
	db, err = sql.Open("postgres", dsn)
	if err != nil {
		log.Fatal("Failed to connect to database:", err)
	}
	defer db.Close()
	
	if err = db.Ping(); err != nil {
		log.Fatal("Failed to ping database:", err)
	}
	
	initDB()
	
	kafkaBrokers := getEnv("KAFKA_BOOTSTRAP_SERVERS", "localhost:9092")
	kafkaWriter = &kafka.Writer{
		Addr:     kafka.TCP(kafkaBrokers),
		Topic:    "order_events",
		Balancer: &kafka.LeastBytes{},
	}
	defer kafkaWriter.Close()
	
	router := gin.Default()
	
	router.GET("/health", healthCheck)
	router.GET("/metrics", gin.WrapH(promhttp.Handler()))
	router.GET("/market/products", getProducts)
	router.GET("/market/products/:id", getProduct)
	router.POST("/market/orders", createOrder)
	router.GET("/market/orders/:id", getOrder)
	router.GET("/market/orders/user/:userId", getUserOrders)
	
	port := getEnv("PORT", "8080")
	log.Printf("Market service starting on port %s", port)
	log.Fatal(http.ListenAndServe(":"+port, router))
}

func initDB() {
	query := `
	CREATE TABLE IF NOT EXISTS products (
		id SERIAL PRIMARY KEY,
		name VARCHAR(255) NOT NULL,
		description TEXT,
		price DOUBLE PRECISION NOT NULL,
		stock INTEGER NOT NULL DEFAULT 0,
		category VARCHAR(100)
	);
	CREATE TABLE IF NOT EXISTS orders (
		id SERIAL PRIMARY KEY,
		user_id BIGINT NOT NULL,
		items JSONB,
		total_amount DOUBLE PRECISION NOT NULL,
		status VARCHAR(50) NOT NULL DEFAULT 'pending',
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
		updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);
	`
	
	_, err := db.Exec(query)
	if err != nil {
		log.Fatal("Failed to initialize database:", err)
	}
}

func healthCheck(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "OK"})
}

func getProducts(c *gin.Context) {
	query := `SELECT id, name, description, price, stock, category FROM products WHERE stock > 0`
	
	rows, err := db.Query(query)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get products"})
		return
	}
	defer rows.Close()
	
	var products []Product
	for rows.Next() {
		var p Product
		err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.Price, &p.Stock, &p.Category)
		if err != nil {
			continue
		}
		products = append(products, p)
	}
	
	c.JSON(http.StatusOK, products)
}

func getProduct(c *gin.Context) {
	id := c.Param("id")
	
	query := `SELECT id, name, description, price, stock, category FROM products WHERE id = $1`
	
	var product Product
	err := db.QueryRow(query, id).Scan(
		&product.ID, &product.Name, &product.Description,
		&product.Price, &product.Stock, &product.Category,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "Product not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get product"})
		return
	}
	
	c.JSON(http.StatusOK, product)
}

func createOrder(c *gin.Context) {
	var req OrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	
	ctx := c.Request.Context()
	tracer := otel.Tracer("market-service")
	ctx, span := tracer.Start(ctx, "createOrder")
	defer span.End()
	
	itemsJSON, _ := json.Marshal(req.Items)
	var totalAmount float64
	
	query := `INSERT INTO orders (user_id, items, total_amount, status)
	          VALUES ($1, $2, $3, 'pending') RETURNING id, created_at, updated_at`
	
	var order Order
	err := db.QueryRowContext(ctx, query, req.UserID, string(itemsJSON), totalAmount).
		Scan(&order.ID, &order.CreatedAt, &order.UpdatedAt)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create order"})
		return
	}
	
	order.UserID = req.UserID
	order.Items = string(itemsJSON)
	order.TotalAmount = totalAmount
	order.Status = "pending"
	
	event := map[string]interface{}{
		"order_id":    order.ID,
		"user_id":     order.UserID,
		"total_amount": order.TotalAmount,
		"status":      order.Status,
		"timestamp":   time.Now().Unix(),
	}
	
	eventJSON, _ := json.Marshal(event)
	kafkaWriter.WriteMessages(ctx, kafka.Message{
		Key:   []byte(fmt.Sprintf("order-%d", order.ID)),
		Value: eventJSON,
	})
	
	ordersTotal.WithLabelValues("pending").Inc()
	
	c.JSON(http.StatusCreated, order)
}

func getOrder(c *gin.Context) {
	id := c.Param("id")
	
	query := `SELECT id, user_id, items, total_amount, status, created_at, updated_at
	          FROM orders WHERE id = $1`
	
	var order Order
	err := db.QueryRow(query, id).Scan(
		&order.ID, &order.UserID, &order.Items,
		&order.TotalAmount, &order.Status, &order.CreatedAt, &order.UpdatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "Order not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get order"})
		return
	}
	
	c.JSON(http.StatusOK, order)
}

func getUserOrders(c *gin.Context) {
	userID := c.Param("userId")
	
	query := `SELECT id, user_id, items, total_amount, status, created_at, updated_at
	          FROM orders WHERE user_id = $1 ORDER BY created_at DESC LIMIT 50`
	
	rows, err := db.Query(query, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get orders"})
		return
	}
	defer rows.Close()
	
	var orders []Order
	for rows.Next() {
		var order Order
		err := rows.Scan(
			&order.ID, &order.UserID, &order.Items,
			&order.TotalAmount, &order.Status, &order.CreatedAt, &order.UpdatedAt,
		)
		if err != nil {
			continue
		}
		orders = append(orders, order)
	}
	
	c.JSON(http.StatusOK, orders)
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

