# Polymarket API Endpoints

Official Documentation: [https://docs.polymarket.com/quickstart/reference/endpoints](https://docs.polymarket.com/quickstart/reference/endpoints)

## 1. REST APIs

### CLOB API (Order Book & Trading)
**Base URL**: `https://clob.polymarket.com`

Core functionality for trading and order management.
- **GET** `/price`: Retrieve current price for a token
- **GET** `/book`: Access order book for a token
- **GET** `/midpoint`: Get midpoint price
- **POST** `/order`: Place an order (Auth required)
- **DELETE** `/order`: Cancel an order (Auth required)

### Gamma API (Markets & Events)
**Base URL**: `https://gamma-api.polymarket.com`

Provides market discovery, metadata, and event information.
- **GET** `/events`: List events
- **GET** `/markets`: List markets
- **GET** `/events/{id}`: Get event details

### Data API (History & Activity)
**Base URL**: `https://data-api.polymarket.com`

Delivers user positions, activity, and historical data.
- **GET** `/positions`: Retrieve user positions
- **GET** `/activity`: Access user activity
- **GET** `/trades`: Obtain trade history

## 2. WebSocket APIs

### CLOB WebSocket
**URL**: `wss://ws-subscriptions-clob.polymarket.com/ws/`

Channels:
- `market`: Order book and price updates (public)
- `user`: Order status updates (authenticated)

### RTDS (Real-Time Data Stream)
**URL**: `wss://ws-live-data.polymarket.com`

Channels:
- Crypto price feeds
- Comment streams

## 3. Rate Limits

- **CLOB API**: 9,000 requests per 10 seconds
- **Gamma API**: 4,000 requests per 10 seconds
- **Data API**: Varies (e.g., `/trades` 200 req/10s)
