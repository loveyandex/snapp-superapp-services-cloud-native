package com.snapp.superapp.auth.controller;

import com.snapp.superapp.auth.dto.AuthResponse;
import com.snapp.superapp.auth.dto.LoginRequest;
import com.snapp.superapp.auth.dto.RegisterRequest;
import com.snapp.superapp.auth.service.AuthService;
import io.micrometer.core.instrument.Counter;
import io.micrometer.core.instrument.MeterRegistry;
import jakarta.validation.Valid;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.*;

@RestController
@RequestMapping("/auth")
public class AuthController {
    @Autowired
    private AuthService authService;
    
    private final Counter loginCounter;
    private final Counter registerCounter;
    
    public AuthController(MeterRegistry registry) {
        this.loginCounter = Counter.builder("auth_login_total")
                .description("Total number of login attempts")
                .register(registry);
        this.registerCounter = Counter.builder("auth_register_total")
                .description("Total number of registrations")
                .register(registry);
    }
    
    @PostMapping("/register")
    public ResponseEntity<AuthResponse> register(@Valid @RequestBody RegisterRequest request) {
        registerCounter.increment();
        return ResponseEntity.ok(authService.register(request));
    }
    
    @PostMapping("/login")
    public ResponseEntity<AuthResponse> login(@Valid @RequestBody LoginRequest request) {
        loginCounter.increment();
        return ResponseEntity.ok(authService.login(request));
    }
    
    @PostMapping("/refresh")
    public ResponseEntity<AuthResponse> refresh(@RequestHeader("Authorization") String authHeader) {
        String refreshToken = authHeader.replace("Bearer ", "");
        return ResponseEntity.ok(authService.refresh(refreshToken));
    }
    
    @GetMapping("/health")
    public ResponseEntity<String> health() {
        return ResponseEntity.ok("OK");
    }
}

