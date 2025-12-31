package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
)

var (
	kafkaReader     *kafka.Reader
	notificationsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "notifications_sent_total",
			Help: "Total number of notifications sent",
		},
		[]string{"type", "status"},
	)
)

func init() {
	prometheus.MustRegister(notificationsTotal)
}

type NotificationEvent struct {
	Type      string                 `json:"type"`
	UserID    int64                  `json:"user_id"`
	Message   string                 `json:"message"`
	Data      map[string]interface{} `json:"data"`
	Timestamp int64                  `json:"timestamp"`
}

func main() {
	kafkaBrokers := getEnv("KAFKA_BOOTSTRAP_SERVERS", "localhost:9092")
	
	// Create Kafka readers for different topics
	topics := []string{"ride_events", "driver_events", "payment_events", "order_events"}
	
	for _, topic := range topics {
		go consumeTopic(topic, kafkaBrokers)
	}
	
	log.Println("Notification service started, consuming from Kafka topics...")
	
	// Keep the service running
	select {}
}

func consumeTopic(topic, brokers string) {
	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:  []string{brokers},
		Topic:    topic,
		GroupID:  "notification-service",
		MinBytes: 10e3,
		MaxBytes: 10e6,
	})
	defer reader.Close()
	
	log.Printf("Consuming from topic: %s", topic)
	
	for {
		ctx := context.Background()
		tracer := otel.Tracer("notification-service")
		ctx, span := tracer.Start(ctx, "consumeNotification")
		
		msg, err := reader.ReadMessage(ctx)
		if err != nil {
			log.Printf("Error reading message from %s: %v", topic, err)
			span.End()
			continue
		}
		
		var event map[string]interface{}
		if err := json.Unmarshal(msg.Value, &event); err != nil {
			log.Printf("Error unmarshaling message: %v", err)
			span.End()
			continue
		}
		
		// Process notification based on event type
		processNotification(topic, event)
		
		span.End()
	}
}

func processNotification(topic string, event map[string]interface{}) {
	// Extract user_id from event
	userID, ok := event["user_id"].(float64)
	if !ok {
		log.Printf("No user_id found in event from %s", topic)
		return
	}
	
	// Determine notification type based on topic
	notificationType := "unknown"
	message := ""
	
	switch topic {
	case "ride_events":
		notificationType = "ride"
		status, _ := event["status"].(string)
		rideID, _ := event["ride_id"].(float64)
		message = fmt.Sprintf("Your ride #%.0f status: %s", rideID, status)
		
	case "driver_events":
		notificationType = "driver"
		action, _ := event["action"].(string)
		message = fmt.Sprintf("Driver update: %s", action)
		
	case "payment_events":
		notificationType = "payment"
		status, _ := event["status"].(string)
		amount, _ := event["amount"].(float64)
		message = fmt.Sprintf("Payment %s: $%.2f", status, amount)
		
	case "order_events":
		notificationType = "order"
		status, _ := event["status"].(string)
		orderID, _ := event["order_id"].(float64)
		message = fmt.Sprintf("Order #%.0f status: %s", orderID, status)
	}
	
	// Send notification (simulated)
	sendNotification(int64(userID), notificationType, message)
	
	notificationsTotal.WithLabelValues(notificationType, "sent").Inc()
}

func sendNotification(userID int64, notificationType, message string) {
	// In production, this would integrate with:
	// - SMS gateway (Twilio, etc.)
	// - Email service (SendGrid, etc.)
	// - Push notification service (FCM, etc.)
	
	log.Printf("[NOTIFICATION] User: %d, Type: %s, Message: %s", userID, notificationType, message)
	
	// Simulate async processing
	go func() {
		time.Sleep(100 * time.Millisecond)
		// Actual notification sending would happen here
	}()
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

