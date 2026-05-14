package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"

	_ "github.com/mattn/go-sqlite3"
	"github.com/mdp/qrterminal/v3"
)

type SendMessageRequest struct {
	Message string `json:"message"`
}

func eventHandler(evt interface{}) {
	switch v := evt.(type) {
	case *events.Message:
		fmt.Printf("Received message from %s: %s\n", v.Info.Sender.String(), v.Message.GetConversation())
	}
}

func setupHTTPServer(client *whatsmeow.Client) {
	http.HandleFunc("/send-message", func(w http.ResponseWriter, r *http.Request) {
		// CORS headers
		w.Header().Set("Access-Control-Allow-Origin", "https://soyasaya.ilmeee.com")
		w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Security-ID")

		// Handle preflight request
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		// Security check
		securityID := r.Header.Get("X-Security-ID")
		if securityID != "soyasaya1" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		var req SendMessageRequest
		err := json.NewDecoder(r.Body).Decode(&req)
		if err != nil {
			http.Error(w, "Invalid JSON", http.StatusBadRequest)
			return
		}

		if req.Message == "" {
			http.Error(w, "Message is empty", http.StatusBadRequest)
			return
		}

		// Target number: 0882-0160-14100 -> 62882016014100
		targetJID := types.NewJID("62882016014100", types.DefaultUserServer)

		_, err = client.SendMessage(context.Background(), targetJID, &waE2E.Message{
			Conversation: &req.Message,
		})
		if err != nil {
			http.Error(w, fmt.Sprintf("Failed to send message: %v", err), http.StatusInternalServerError)
			return
		}

		w.WriteHeader(http.StatusOK)
		w.Write([]byte("Message sent successfully"))
		fmt.Printf("Sent message to %s: %s\n", targetJID.String(), req.Message)
	})

	fmt.Println("HTTP server starting on :8080")
	go func() {
		if err := http.ListenAndServe(":8080", nil); err != nil {
			fmt.Printf("HTTP server failed: %v\n", err)
		}
	}()
}

func main() {
	dbLog := waLog.Stdout("Database", "DEBUG", true)
	// Create a local sqlite database to store session data
	container, err := sqlstore.New(context.Background(), "sqlite3", "file:examplestore.db?_foreign_keys=on", dbLog)
	if err != nil {
		panic(err)
	}

	deviceRes, err := container.GetFirstDevice(context.Background())
	if err != nil {
		panic(err)
	}

	clientLog := waLog.Stdout("Client", "DEBUG", true)
	client := whatsmeow.NewClient(deviceRes, clientLog)
	client.AddEventHandler(eventHandler)

	if client.Store.ID == nil {
		// No saved session, get QR code
		qrChan, _ := client.GetQRChannel(context.Background())
		err = client.Connect()
		if err != nil {
			panic(err)
		}
		for evt := range qrChan {
			if evt.Event == "code" {
				// Render the QR code in the terminal
				qrterminal.GenerateHalfBlock(evt.Code, qrterminal.L, os.Stdout)
				fmt.Println("QR Code URL:", evt.Code)
			} else {
				fmt.Println("Login event:", evt.Event)
			}
		}
	} else {
		// Already logged in, just connect
		err = client.Connect()
		if err != nil {
			panic(err)
		}
	}

	// Start API server
	setupHTTPServer(client)

	// Wait for interrupt to exit
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	<-c

	client.Disconnect()
}
