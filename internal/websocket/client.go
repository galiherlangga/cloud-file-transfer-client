package websocket

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/galiherlangga/cloud-file-transfer-client/internal/config"
	"github.com/galiherlangga/cloud-file-transfer-client/internal/logger"
	"github.com/gorilla/websocket"
)

type MessageType string

const (
	MessageTypePing      MessageType = "ping"
	MessageTypePong      MessageType = "pong"
	MessageTypeSendFile  MessageType = "send_file"
	MessageTypeListFiles MessageType = "list_files"
	MessageTypeAck       MessageType = "ack"
	MessageTypeError     MessageType = "error"
	MessageTypeProgress  MessageType = "progress"
)

type Message struct {
	Action    string                 `json:"action"`
	Command   string                 `json:"command,omitempty"`
	Type      MessageType            `json:"type,omitempty"`
	Data      map[string]interface{} `json:"data,omitempty"`
	Timestamp time.Time              `json:"timestamp"`
	ID        string                 `json:"id,omitempty"`
}

type ConnectionState int

const (
	StateDisconnected ConnectionState = iota
	StateConnecting
	StateConnected
	StateReconnecting
)

func (s ConnectionState) String() string {
	switch s {
	case StateDisconnected:
		return "disconnected"
	case StateConnecting:
		return "connecting"
	case StateConnected:
		return "connected"
	case StateReconnecting:
		return "reconnecting"
	default:
		return "unknown"
	}
}

type ConnectionStats struct {
	ConnectedAt       time.Time `json:"connected_at"`
	LastMessageAt     time.Time `json:"last_message_at"`
	ReconnectAttempts int       `json:"reconnect_attempts"`
	MessagesSent      int64     `json:"messages_sent"`
	MessagesReceived  int64     `json:"messages_received"`
	BytesSent         int64     `json:"bytes_sent"`
	BytesReceived     int64     `json:"bytes_received"`
	Uptime            string    `json:"uptime"`
}

type MessageHandler func(message *Message) error

// Client represents a WebSocket client
type Client struct {
	config        *config.Config
	logger        *logger.Logger
	conn          *websocket.Conn
	state         ConnectionState
	stateMutex    sync.RWMutex
	ctx           context.Context
	cancel        context.CancelFunc
	messageQueue  chan *Message
	handlers      map[MessageType]MessageHandler
	handlersMutex sync.RWMutex
	stats         ConnectionStats
	statsMutex    sync.RWMutex
	reconnectChan chan struct{}
	stopReconnect chan struct{}
	writeMutex    sync.Mutex
	lastPong      time.Time
	pongMutex     sync.RWMutex
}

// ClientOptions contains options for creating a new client
type ClientOptions struct {
	Config           *config.Config
	Logger           *logger.Logger
	MessageQueueSize int
}

// New creates a new WebSocket client
func New(options ClientOptions) *Client {
	ctx, cancel := context.WithCancel(context.Background())

	queueSize := options.MessageQueueSize
	if queueSize == 0 {
		queueSize = 100 // Default queue size
	}

	client := &Client{
		config:        options.Config,
		logger:        options.Logger,
		state:         StateDisconnected,
		ctx:           ctx,
		cancel:        cancel,
		messageQueue:  make(chan *Message, queueSize),
		handlers:      make(map[MessageType]MessageHandler),
		reconnectChan: make(chan struct{}, 1),
		stopReconnect: make(chan struct{}, 1),
		lastPong:      time.Now(),
	}

	// Register default handlers
	client.RegisterHandler(MessageTypePing, client.handlePing)
	client.RegisterHandler(MessageTypePong, client.handlePong)

	return client
}

// RegisterHandler registers a message handler for a specific message type
func (c *Client) RegisterHandler(msgType MessageType, handler MessageHandler) {
	c.handlersMutex.Lock()
	defer c.handlersMutex.Unlock()
	c.handlers[msgType] = handler
}

// Connect establishes a WebSocket connection to the server
func (c *Client) Connect() error {
	c.setState(StateConnecting)

	c.logger.LogConnection("connecting", logger.Fields{
		"server_url": c.config.Server.URL,
		"client_id":  c.config.Client.ID,
	})

	// Parse server URL
	serverURL, err := url.Parse(c.config.Server.URL)
	if err != nil {
		c.setState(StateDisconnected)
		return fmt.Errorf("invalid server URL: %w", err)
	}

	// Add client ID as query parameter
	query := serverURL.Query()
	query.Set("id", c.config.Client.ID)
	serverURL.RawQuery = query.Encode()

	// Create HTTP headers
	headers := http.Header{}
	if c.config.Server.APIKey != "" {
		headers.Set("Authorization", "Bearer "+c.config.Server.APIKey)
		headers.Set("X-API-Key", c.config.Server.APIKey)
	}
	headers.Set("User-Agent", "File-Transfer-Client/1.0.0")

	// Create dialer with simplified configuration
	dialer := &websocket.Dialer{
		HandshakeTimeout: c.config.GetConnectionTimeout(),
		ReadBufferSize:   4096, // Fixed buffer size
		WriteBufferSize:  4096, // Fixed buffer size
	}

	// Connect to WebSocket
	conn, resp, err := dialer.DialContext(c.ctx, serverURL.String(), headers)
	if err != nil {
		c.setState(StateDisconnected)
		c.logger.LogConnectionError("connect_failed", err, logger.Fields{
			"server_url": serverURL.String(),
			"client_id":  c.config.Client.ID,
		})
		if resp != nil {
			c.logger.WithFields(logger.Fields{
				"status_code": resp.StatusCode,
				"status":      resp.Status,
			}).Error("WebSocket handshake failed")
		}
		return fmt.Errorf("failed to connect to WebSocket: %w", err)
	}

	if resp != nil {
		resp.Body.Close()
	}

	c.conn = conn
	c.setState(StateConnected)

	// Update connection stats
	c.updateConnectStats()

	c.logger.LogConnection("connected", logger.Fields{
		"server_url": serverURL.String(),
		"client_id":  c.config.Client.ID,
	})

	// Start connection handlers
	go c.readPump()
	go c.writePump()
	go c.pingHandler()

	return nil
}

// Disconnect closes the WebSocket connection
func (c *Client) Disconnect() error {
	c.logger.LogConnection("disconnecting", logger.Fields{
		"client_id": c.config.Client.ID,
	})

	// Stop reconnection attempts
	select {
	case c.stopReconnect <- struct{}{}:
	default:
	}

	// Close connection if it exists
	if c.conn != nil {
		c.writeMutex.Lock()
		err := c.conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
		c.writeMutex.Unlock()

		if err != nil {
			c.logger.LogConnectionError("close_message_failed", err, nil)
		}

		c.conn.Close()
		c.conn = nil
	}

	c.setState(StateDisconnected)

	c.logger.LogConnection("disconnected", logger.Fields{
		"client_id": c.config.Client.ID,
	})

	return nil
}

// SendMessage sends a message to the server
func (c *Client) SendMessage(message *Message) error {
	if c.getState() != StateConnected {
		return fmt.Errorf("not connected to server")
	}

	message.Timestamp = time.Now()

	select {
	case c.messageQueue <- message:
		return nil
	case <-c.ctx.Done():
		return c.ctx.Err()
	default:
		return fmt.Errorf("message queue is full")
	}
}

// SendAck sends an acknowledgment message
func (c *Client) SendAck(messageID string, success bool, errorMsg string) error {
	ackMessage := &Message{
		Type: MessageTypeAck,
		Data: map[string]interface{}{
			"message_id": messageID,
			"success":    success,
		},
	}

	if errorMsg != "" {
		ackMessage.Data["error"] = errorMsg
	}

	return c.SendMessage(ackMessage)
}

// GetState returns the current connection state
func (c *Client) GetState() ConnectionState {
	return c.getState()
}

// GetStats returns current connection statistics
func (c *Client) GetStats() ConnectionStats {
	c.statsMutex.RLock()
	defer c.statsMutex.RUnlock()

	stats := c.stats
	if c.getState() == StateConnected && !c.stats.ConnectedAt.IsZero() {
		stats.Uptime = time.Since(c.stats.ConnectedAt).String()
	}

	return stats
}

// IsConnected returns true if the client is connected
func (c *Client) IsConnected() bool {
	return c.getState() == StateConnected
}

// StartReconnectLoop starts the automatic reconnection loop
func (c *Client) StartReconnectLoop() {
	go c.reconnectLoop()
}

// Close gracefully shuts down the client
func (c *Client) Close() error {
	c.logger.LogConnection("closing", logger.Fields{
		"client_id": c.config.Client.ID,
	})

	// Cancel context to signal shutdown
	c.cancel()

	// Disconnect from server
	if err := c.Disconnect(); err != nil {
		c.logger.LogConnectionError("close_disconnect_failed", err, nil)
	}

	return nil
}

// Private methods

func (c *Client) setState(state ConnectionState) {
	c.stateMutex.Lock()
	defer c.stateMutex.Unlock()

	oldState := c.state
	c.state = state

	if oldState != state {
		c.logger.LogConnection("state_changed", logger.Fields{
			"from": oldState.String(),
			"to":   state.String(),
		})
	}
}

func (c *Client) getState() ConnectionState {
	c.stateMutex.RLock()
	defer c.stateMutex.RUnlock()
	return c.state
}

func (c *Client) updateConnectStats() {
	c.statsMutex.Lock()
	defer c.statsMutex.Unlock()
	c.stats.ConnectedAt = time.Now()
	c.stats.ReconnectAttempts = 0
}

func (c *Client) incrementReconnectAttempts() {
	c.statsMutex.Lock()
	defer c.statsMutex.Unlock()
	c.stats.ReconnectAttempts++
}

func (c *Client) updateMessageStats(sent bool, size int64) {
	c.statsMutex.Lock()
	defer c.statsMutex.Unlock()

	if sent {
		c.stats.MessagesSent++
		c.stats.BytesSent += size
	} else {
		c.stats.MessagesReceived++
		c.stats.BytesReceived += size
		c.stats.LastMessageAt = time.Now()
	}
}

func (c *Client) readPump() {
	defer func() {
		if c.conn != nil {
			c.conn.Close()
		}
	}()

	// Set read deadline and pong handler (simplified)
	heartbeatTimeout := c.config.GetHeartbeatInterval() * 2 // 2x heartbeat interval for timeout
	c.conn.SetReadDeadline(time.Now().Add(heartbeatTimeout))
	c.conn.SetPongHandler(func(string) error {
		c.updatePongTime()
		c.conn.SetReadDeadline(time.Now().Add(heartbeatTimeout))
		return nil
	})

	for {
		select {
		case <-c.ctx.Done():
			return
		default:
		}

		messageType, data, err := c.conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				c.logger.LogConnectionError("read_error", err, nil)
			}

			c.setState(StateDisconnected)

			// Trigger reconnection if enabled
			if c.config.Connection.ReconnectAttempts > 0 {
				select {
				case c.reconnectChan <- struct{}{}:
				default:
				}
			}
			return
		}

		if messageType == websocket.TextMessage {
			c.updateMessageStats(false, int64(len(data)))

			var message Message
			if err := json.Unmarshal(data, &message); err != nil {
				c.logger.LogConnectionError("message_unmarshal_error", err, logger.Fields{
					"raw_message": string(data),
				})
				continue
			}

			c.logger.LogWebSocketEvent("message_received", logger.Fields{
				"action": message.Action,
				"type":   string(message.Type),
				"id":     message.ID,
			})

			// Handle the message
			go c.handleMessage(&message)
		}
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(54 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-c.ctx.Done():
			return
		case message := <-c.messageQueue:
			c.writeMutex.Lock()

			if c.conn == nil {
				c.writeMutex.Unlock()
				c.logger.LogWebSocketError("write_no_connection", fmt.Errorf("no connection available"), nil)
				continue
			}

			data, err := json.Marshal(message)
			if err != nil {
				c.writeMutex.Unlock()
				c.logger.LogWebSocketError("message_marshal_error", err, logger.Fields{
					"message": message,
				})
				continue
			}

			if err := c.conn.WriteMessage(websocket.TextMessage, data); err != nil {
				c.writeMutex.Unlock()
				c.logger.LogWebSocketError("write_error", err, nil)
				c.setState(StateDisconnected)

				// Trigger reconnection if enabled
				if c.config.Connection.ReconnectAttempts > 0 {
					select {
					case c.reconnectChan <- struct{}{}:
					default:
					}
				}
				return
			}

			c.updateMessageStats(true, int64(len(data)))
			c.writeMutex.Unlock()

			c.logger.LogWebSocketEvent("message_sent", logger.Fields{
				"action": message.Action,
				"type":   string(message.Type),
				"size":   len(data),
			})
		}
	}
}

func (c *Client) pingHandler() {
	if c.config.Connection.HeartbeatInterval <= 0 {
		return
	}

	ticker := time.NewTicker(c.config.GetHeartbeatInterval())
	defer ticker.Stop()

	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
			if c.getState() != StateConnected {
				continue
			}

			// Check if we've received a pong recently
			c.pongMutex.RLock()
			lastPong := c.lastPong
			c.pongMutex.RUnlock()

			if time.Since(lastPong) > c.config.GetHeartbeatInterval()*3 {
				c.logger.LogWebSocketError("ping_timeout", fmt.Errorf("no pong received"), logger.Fields{
					"last_pong": lastPong,
				})

				c.setState(StateDisconnected)
				if c.conn != nil {
					c.conn.Close()
				}

				// Trigger reconnection if enabled
				if c.config.Connection.ReconnectAttempts > 0 {
					select {
					case c.reconnectChan <- struct{}{}:
					default:
					}
				}
				continue
			}

			// Send ping
			pingMessage := &Message{
				Type:      MessageTypePing,
				Timestamp: time.Now(),
			}

			select {
			case c.messageQueue <- pingMessage:
			default:
				c.logger.LogWebSocketError("ping_queue_full", fmt.Errorf("message queue full"), nil)
			}
		}
	}
}

func (c *Client) reconnectLoop() {
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-c.stopReconnect:
			return
		case <-c.reconnectChan:
			c.performReconnect()
		}
	}
}

func (c *Client) performReconnect() {
	if c.config.Connection.ReconnectAttempts <= 0 {
		return
	}

	c.setState(StateReconnecting)

	attempt := 0
	maxRetries := c.config.Connection.ReconnectAttempts

	for {
		select {
		case <-c.ctx.Done():
			return
		case <-c.stopReconnect:
			return
		default:
		}

		if maxRetries > 0 && attempt >= maxRetries {
			c.logger.LogConnectionError("reconnect_max_attempts", fmt.Errorf("maximum reconnect attempts exceeded"), logger.Fields{
				"max_retries": maxRetries,
				"attempts":    attempt,
			})
			c.setState(StateDisconnected)
			return
		}

		c.incrementReconnectAttempts()

		c.logger.LogConnection("reconnect_attempt", logger.Fields{
			"attempt": attempt + 1,
		})

		if err := c.Connect(); err == nil {
			c.logger.LogConnection("reconnect_success", logger.Fields{
				"attempts": attempt + 1,
			})
			return
		}

		attempt++

		// Wait before next attempt with fixed interval
		interval := c.config.GetReconnectInterval()
		c.logger.LogConnection("reconnect_wait", logger.Fields{
			"interval": interval.String(),
			"attempt":  attempt,
		})

		select {
		case <-c.ctx.Done():
			return
		case <-c.stopReconnect:
			return
		case <-time.After(interval):
			continue
		}
	}
}

func (c *Client) handleMessage(message *Message) {
	// Determine message type
	msgType := MessageType(message.Action)
	if message.Type != "" {
		msgType = message.Type
	}

	// Find and execute handler
	c.handlersMutex.RLock()
	handler, exists := c.handlers[msgType]
	c.handlersMutex.RUnlock()

	if !exists {
		c.logger.LogWebSocketError("no_handler", fmt.Errorf("no handler for message type: %s", msgType), logger.Fields{
			"message_type": string(msgType),
			"action":       message.Action,
		})

		// Send error acknowledgment if message has ID
		if message.ID != "" {
			c.SendAck(message.ID, false, fmt.Sprintf("no handler for message type: %s", msgType))
		}
		return
	}

	// Execute handler
	if err := handler(message); err != nil {
		c.logger.LogWebSocketError("handler_error", err, logger.Fields{
			"message_type": string(msgType),
			"action":       message.Action,
			"message_id":   message.ID,
		})

		// Send error acknowledgment if message has ID
		if message.ID != "" {
			c.SendAck(message.ID, false, err.Error())
		}
	} else {
		// Send success acknowledgment if message has ID
		if message.ID != "" {
			c.SendAck(message.ID, true, "")
		}
	}
}

func (c *Client) handlePing(message *Message) error {
	c.logger.LogWebSocketEvent("ping_received", nil)

	pongMessage := &Message{
		Type:      MessageTypePong,
		Timestamp: time.Now(),
	}

	return c.SendMessage(pongMessage)
}

func (c *Client) handlePong(message *Message) error {
	c.logger.LogWebSocketEvent("pong_received", nil)
	c.updatePongTime()
	return nil
}

func (c *Client) updatePongTime() {
	c.pongMutex.Lock()
	defer c.pongMutex.Unlock()
	c.lastPong = time.Now()
}

func (c *Client) createTLSConfig() *tls.Config {
	// TODO: Implement TLS configuration
	// This would include certificate loading and validation settings
	return nil
}
