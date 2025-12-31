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
	"go.opentelemetry.io/otel/trace"
)

var (
	db                *sql.DB
	kafkaWriter       *kafka.Writer
	driverActionsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "driver_actions_total",
			Help: "Total number of driver actions",
		},
		[]string{"action"},
	)
)

func init() {
	prometheus.MustRegister(driverActionsTotal)
}

type Driver struct {
	ID          int64     `json:"id"`
	UserID      int64     `json:"user_id"`
	IsAvailable bool      `json:"is_available"`
	Latitude    float64   `json:"latitude"`
	Longitude   float64   `json:"longitude"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type DriverAvailabilityRequest struct {
	UserID     int64   `json:"user_id" binding:"required"`
	IsAvailable bool   `json:"is_available" binding:"required"`
	Latitude   float64 `json:"latitude"`
	Longitude  float64 `json:"longitude"`
}

type AcceptRideRequest struct {
	DriverID int64 `json:"driver_id" binding:"required"`
	RideID   int64 `json:"ride_id" binding:"required"`
}

func main() {
	var err error
	
	// Database connection
	dbHost := getEnv("DB_HOST", "localhost")
	dbPort := getEnv("DB_PORT", "5432")
	dbUser := getEnv("DB_USER", "postgres")
	dbPassword := getEnv("DB_PASSWORD", "postgres")
	dbName := getEnv("DB_NAME", "snapp_driver")
	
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
	
	// Initialize database schema
	initDB()
	
	// Kafka writer
	kafkaBrokers := getEnv("KAFKA_BOOTSTRAP_SERVERS", "localhost:9092")
	kafkaWriter = &kafka.Writer{
		Addr:     kafka.TCP(kafkaBrokers),
		Topic:    "driver_events",
		Balancer: &kafka.LeastBytes{},
	}
	defer kafkaWriter.Close()
	
	// Router
	router := gin.Default()
	
	// Routes
	router.GET("/health", healthCheck)
	router.GET("/metrics", gin.WrapH(promhttp.Handler()))
	router.POST("/driver/availability", updateAvailability)
	router.GET("/driver/:userId", getDriver)
	router.POST("/driver/accept-ride", acceptRide)
	router.GET("/driver/available", getAvailableDrivers)
	
	port := getEnv("PORT", "8080")
	log.Printf("Driver service starting on port %s", port)
	log.Fatal(http.ListenAndServe(":"+port, router))
}

func initDB() {
	query := `
	CREATE TABLE IF NOT EXISTS drivers (
		id SERIAL PRIMARY KEY,
		user_id BIGINT NOT NULL UNIQUE,
		is_available BOOLEAN NOT NULL DEFAULT false,
		latitude DOUBLE PRECISION,
		longitude DOUBLE PRECISION,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
		updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_drivers_available ON drivers(is_available);
	`
	
	_, err := db.Exec(query)
	if err != nil {
		log.Fatal("Failed to initialize database:", err)
	}
}

func healthCheck(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "OK"})
}

func updateAvailability(c *gin.Context) {
	var req DriverAvailabilityRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	
	ctx := c.Request.Context()
	tracer := otel.Tracer("driver-service")
	ctx, span := tracer.Start(ctx, "updateAvailability")
	defer span.End()
	
	// Upsert driver
	query := `INSERT INTO drivers (user_id, is_available, latitude, longitude, updated_at)
	          VALUES ($1, $2, $3, $4, CURRENT_TIMESTAMP)
	          ON CONFLICT (user_id) DO UPDATE SET
	          is_available = EXCLUDED.is_available,
	          latitude = EXCLUDED.latitude,
	          longitude = EXCLUDED.longitude,
	          updated_at = CURRENT_TIMESTAMP
	          RETURNING id, created_at, updated_at`
	
	var driver Driver
	err := db.QueryRowContext(ctx, query, req.UserID, req.IsAvailable, req.Latitude, req.Longitude).
		Scan(&driver.ID, &driver.CreatedAt, &driver.UpdatedAt)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update availability"})
		return
	}
	
	driver.UserID = req.UserID
	driver.IsAvailable = req.IsAvailable
	driver.Latitude = req.Latitude
	driver.Longitude = req.Longitude
	
	// Publish event
	event := map[string]interface{}{
		"driver_id":   driver.ID,
		"user_id":     driver.UserID,
		"is_available": driver.IsAvailable,
		"latitude":    driver.Latitude,
		"longitude":   driver.Longitude,
		"timestamp":   time.Now().Unix(),
	}
	
	eventJSON, _ := json.Marshal(event)
	kafkaWriter.WriteMessages(ctx, kafka.Message{
		Key:   []byte(fmt.Sprintf("driver-%d", driver.ID)),
		Value: eventJSON,
	})
	
	driverActionsTotal.WithLabelValues("availability_update").Inc()
	
	c.JSON(http.StatusOK, driver)
}

func getDriver(c *gin.Context) {
	userID := c.Param("userId")
	
	query := `SELECT id, user_id, is_available, latitude, longitude, created_at, updated_at
	          FROM drivers WHERE user_id = $1`
	
	var driver Driver
	err := db.QueryRow(query, userID).Scan(
		&driver.ID, &driver.UserID, &driver.IsAvailable,
		&driver.Latitude, &driver.Longitude, &driver.CreatedAt, &driver.UpdatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "Driver not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get driver"})
		return
	}
	
	c.JSON(http.StatusOK, driver)
}

func acceptRide(c *gin.Context) {
	var req AcceptRideRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	
	ctx := c.Request.Context()
	tracer := otel.Tracer("driver-service")
	ctx, span := tracer.Start(ctx, "acceptRide")
	defer span.End()
	
	// Publish event
	event := map[string]interface{}{
		"driver_id": req.DriverID,
		"ride_id":   req.RideID,
		"action":    "accepted",
		"timestamp": time.Now().Unix(),
	}
	
	eventJSON, _ := json.Marshal(event)
	kafkaWriter.WriteMessages(ctx, kafka.Message{
		Key:   []byte(fmt.Sprintf("ride-%d", req.RideID)),
		Value: eventJSON,
	})
	
	driverActionsTotal.WithLabelValues("accept_ride").Inc()
	
	c.JSON(http.StatusOK, gin.H{"message": "Ride accepted", "ride_id": req.RideID})
}

func getAvailableDrivers(c *gin.Context) {
	query := `SELECT id, user_id, is_available, latitude, longitude, created_at, updated_at
	          FROM drivers WHERE is_available = true`
	
	rows, err := db.Query(query)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get drivers"})
		return
	}
	defer rows.Close()
	
	var drivers []Driver
	for rows.Next() {
		var driver Driver
		err := rows.Scan(
			&driver.ID, &driver.UserID, &driver.IsAvailable,
			&driver.Latitude, &driver.Longitude, &driver.CreatedAt, &driver.UpdatedAt,
		)
		if err != nil {
			continue
		}
		drivers = append(drivers, driver)
	}
	
	c.JSON(http.StatusOK, drivers)
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

