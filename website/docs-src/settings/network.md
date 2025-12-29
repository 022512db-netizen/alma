# Network Settings

Configure network connectivity and proxy settings.

## Proxy Configuration

### Enable Proxy
Toggle proxy for all network requests.

### Proxy Type
- **HTTP**: Standard HTTP proxy
- **HTTPS**: Secure HTTP proxy
- **SOCKS5**: SOCKS5 proxy

### Proxy Address
Enter your proxy server address:
```
http://proxy.example.com:8080
socks5://127.0.0.1:1080
```

### Authentication
If your proxy requires authentication:
- **Username**: Proxy username
- **Password**: Proxy password

## Connection Settings

### Timeout
Request timeout in seconds (5-300).

Increase for slow connections or large responses.

### Retry Attempts
Number of retry attempts for failed requests (0-5).

### User Agent
Custom User-Agent header for requests.

Leave empty for default.

## Testing Connection

1. Configure your proxy settings
2. Click **Test Proxy**
3. Check the result

The test verifies:
- Connection to proxy
- Internet access through proxy
- Response time

## Common Proxy Configurations

### Corporate Proxy
```
Type: HTTP
Address: http://proxy.company.com:8080
Auth: Required
```

### VPN/SOCKS
```
Type: SOCKS5
Address: socks5://127.0.0.1:1080
Auth: Optional
```

### Clash/V2Ray
```
Type: HTTP
Address: http://127.0.0.1:7890
Auth: Not required
```

## Troubleshooting

### "Connection Failed"
- Verify proxy address and port
- Check if proxy server is running
- Test proxy with another application

### "Authentication Failed"
- Verify username and password
- Check proxy server logs
- Ensure account is active

### "Timeout"
- Increase timeout value
- Check network connectivity
- Verify proxy is not overloaded

### "SSL Error"
- Check proxy supports HTTPS
- Verify SSL certificates
- Try HTTP proxy type
