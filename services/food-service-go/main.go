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
			Name: "food_orders_total",
			Help: "Total number of food orders",
		},
		[]string{"status"},
	)
)

func init() {
	prometheus.MustRegister(ordersTotal)
}

type Restaurant struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Address   string    `json:"address"`
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	CreatedAt time.Time `json:"created_at"`
}

type MenuItem struct {
	ID           int64   `json:"id"`
	RestaurantID int64   `json:"restaurant_id"`
	Name         string  `json:"name"`
	Description  string  `json:"description"`
	Price        float64 `json:"price"`
}

type Order struct {
	ID           int64     `json:"id"`
	UserID       int64     `json:"user_id"`
	RestaurantID int64     `json:"restaurant_id"`
	Items        string    `json:"items"` // JSON string
	TotalAmount  float64   `json:"total_amount"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type OrderRequest struct {
	UserID       int64              `json:"user_id" binding:"required"`
	RestaurantID int64              `json:"restaurant_id" binding:"required"`
	Items        []OrderItemRequest `json:"items" binding:"required"`
}

type OrderItemRequest struct {
	MenuItemID int64 `json:"menu_item_id" binding:"required"`
	Quantity   int   `json:"quantity" binding:"required"`
}

func main() {
	var err error
	
	dbHost := getEnv("DB_HOST", "localhost")
	dbPort := getEnv("DB_PORT", "5432")
	dbUser := getEnv("DB_USER", "postgres")
	dbPassword := getEnv("DB_PASSWORD", "postgres")
	dbName := getEnv("DB_NAME", "snapp_food")
	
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
	router.GET("/food/restaurants", getRestaurants)
	router.GET("/food/restaurants/:id/menu", getMenu)
	router.POST("/food/orders", createOrder)
	router.GET("/food/orders/:id", getOrder)
	router.GET("/food/orders/user/:userId", getUserOrders)
	
	port := getEnv("PORT", "8080")
	log.Printf("Food service starting on port %s", port)
	log.Fatal(http.ListenAndServe(":"+port, router))
}

func initDB() {
	query := `
	CREATE TABLE IF NOT EXISTS restaurants (
		id SERIAL PRIMARY KEY,
		name VARCHAR(255) NOT NULL,
		address TEXT,
		latitude DOUBLE PRECISION,
		longitude DOUBLE PRECISION,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS menu_items (
		id SERIAL PRIMARY KEY,
		restaurant_id BIGINT NOT NULL REFERENCES restaurants(id),
		name VARCHAR(255) NOT NULL,
		description TEXT,
		price DOUBLE PRECISION NOT NULL
	);
	CREATE TABLE IF NOT EXISTS orders (
		id SERIAL PRIMARY KEY,
		user_id BIGINT NOT NULL,
		restaurant_id BIGINT NOT NULL REFERENCES restaurants(id),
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

func getRestaurants(c *gin.Context) {
	query := `SELECT id, name, address, latitude, longitude, created_at FROM restaurants`
	
	rows, err := db.Query(query)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get restaurants"})
		return
	}
	defer rows.Close()
	
	var restaurants []Restaurant
	for rows.Next() {
		var r Restaurant
		err := rows.Scan(&r.ID, &r.Name, &r.Address, &r.Latitude, &r.Longitude, &r.CreatedAt)
		if err != nil {
			continue
		}
		restaurants = append(restaurants, r)
	}
	
	c.JSON(http.StatusOK, restaurants)
}

func getMenu(c *gin.Context) {
	restaurantID := c.Param("id")
	
	query := `SELECT id, restaurant_id, name, description, price FROM menu_items WHERE restaurant_id = $1`
	
	rows, err := db.Query(query, restaurantID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get menu"})
		return
	}
	defer rows.Close()
	
	var items []MenuItem
	for rows.Next() {
		var item MenuItem
		err := rows.Scan(&item.ID, &item.RestaurantID, &item.Name, &item.Description, &item.Price)
		if err != nil {
			continue
		}
		items = append(items, item)
	}
	
	c.JSON(http.StatusOK, items)
}

func createOrder(c *gin.Context) {
	var req OrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	
	ctx := c.Request.Context()
	tracer := otel.Tracer("food-service")
	ctx, span := tracer.Start(ctx, "createOrder")
	defer span.End()
	
	// Calculate total
	var totalAmount float64
	itemsJSON, _ := json.Marshal(req.Items)
	
	// Insert order
	query := `INSERT INTO orders (user_id, restaurant_id, items, total_amount, status)
	          VALUES ($1, $2, $3, $4, 'pending') RETURNING id, created_at, updated_at`
	
	var order Order
	err := db.QueryRowContext(ctx, query, req.UserID, req.RestaurantID, string(itemsJSON), totalAmount).
		Scan(&order.ID, &order.CreatedAt, &order.UpdatedAt)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create order"})
		return
	}
	
	order.UserID = req.UserID
	order.RestaurantID = req.RestaurantID
	order.Items = string(itemsJSON)
	order.TotalAmount = totalAmount
	order.Status = "pending"
	
	// Publish event
	event := map[string]interface{}{
		"order_id":     order.ID,
		"user_id":      order.UserID,
		"restaurant_id": order.RestaurantID,
		"total_amount": order.TotalAmount,
		"status":       order.Status,
		"timestamp":    time.Now().Unix(),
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
	
	query := `SELECT id, user_id, restaurant_id, items, total_amount, status, created_at, updated_at
	          FROM orders WHERE id = $1`
	
	var order Order
	err := db.QueryRow(query, id).Scan(
		&order.ID, &order.UserID, &order.RestaurantID, &order.Items,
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
	
	query := `SELECT id, user_id, restaurant_id, items, total_amount, status, created_at, updated_at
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
			&order.ID, &order.UserID, &order.RestaurantID, &order.Items,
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

