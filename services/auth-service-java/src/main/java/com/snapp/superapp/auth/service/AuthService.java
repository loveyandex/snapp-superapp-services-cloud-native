package com.snapp.superapp.auth.service;

import com.snapp.superapp.auth.dto.AuthResponse;
import com.snapp.superapp.auth.dto.LoginRequest;
import com.snapp.superapp.auth.dto.RegisterRequest;
import com.snapp.superapp.auth.model.Role;
import com.snapp.superapp.auth.model.User;
import com.snapp.superapp.auth.repository.UserRepository;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.security.crypto.password.PasswordEncoder;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;

import java.util.Set;
import java.util.stream.Collectors;

@Service
public class AuthService {
    @Autowired
    private UserRepository userRepository;
    
    @Autowired
    private PasswordEncoder passwordEncoder;
    
    @Autowired
    private JwtService jwtService;
    
    @Transactional
    public AuthResponse register(RegisterRequest request) {
        if (userRepository.existsByUsername(request.getUsername())) {
            throw new RuntimeException("Username already exists");
        }
        if (userRepository.existsByEmail(request.getEmail())) {
            throw new RuntimeException("Email already exists");
        }
        
        User user = new User();
        user.setUsername(request.getUsername());
        user.setEmail(request.getEmail());
        user.setPassword(passwordEncoder.encode(request.getPassword()));
        user.setFirstName(request.getFirstName());
        user.setLastName(request.getLastName());
        user.setPhoneNumber(request.getPhoneNumber());
        
        Set<Role> roles = request.getRoles() != null && !request.getRoles().isEmpty()
                ? request.getRoles().stream()
                    .map(r -> Role.valueOf(r.toUpperCase()))
                    .collect(Collectors.toSet())
                : Set.of(Role.USER);
        user.setRoles(roles);
        
        user = userRepository.save(user);
        
        Set<String> roleStrings = user.getRoles().stream()
                .map(Enum::name)
                .collect(Collectors.toSet());
        
        String accessToken = jwtService.generateToken(user.getUsername(), user.getId(), roleStrings);
        String refreshToken = jwtService.generateRefreshToken(user.getUsername());
        
        return new AuthResponse(accessToken, refreshToken, user.getId(), 
                               user.getUsername(), user.getEmail(), roleStrings);
    }
    
    public AuthResponse login(LoginRequest request) {
        User user = userRepository.findByUsername(request.getUsername())
                .orElseThrow(() -> new RuntimeException("Invalid credentials"));
        
        if (!passwordEncoder.matches(request.getPassword(), user.getPassword())) {
            throw new RuntimeException("Invalid credentials");
        }
        
        if (!user.isEnabled()) {
            throw new RuntimeException("User account is disabled");
        }
        
        Set<String> roles = user.getRoles().stream()
                .map(Enum::name)
                .collect(Collectors.toSet());
        
        String accessToken = jwtService.generateToken(user.getUsername(), user.getId(), roles);
        String refreshToken = jwtService.generateRefreshToken(user.getUsername());
        
        return new AuthResponse(accessToken, refreshToken, user.getId(), 
                               user.getUsername(), user.getEmail(), roles);
    }
    
    public AuthResponse refresh(String refreshToken) {
        String username = jwtService.extractUsername(refreshToken);
        User user = userRepository.findByUsername(username)
                .orElseThrow(() -> new RuntimeException("Invalid refresh token"));
        
        if (!jwtService.validateToken(refreshToken, username)) {
            throw new RuntimeException("Invalid refresh token");
        }
        
        Set<String> roles = user.getRoles().stream()
                .map(Enum::name)
                .collect(Collectors.toSet());
        
        String newAccessToken = jwtService.generateToken(user.getUsername(), user.getId(), roles);
        String newRefreshToken = jwtService.generateRefreshToken(user.getUsername());
        
        return new AuthResponse(newAccessToken, newRefreshToken, user.getId(), 
                               user.getUsername(), user.getEmail(), roles);
    }
}

