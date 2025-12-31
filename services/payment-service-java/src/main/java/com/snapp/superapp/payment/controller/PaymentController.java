package com.snapp.superapp.payment.controller;

import com.snapp.superapp.payment.dto.PaymentRequest;
import com.snapp.superapp.payment.dto.RefundRequest;
import com.snapp.superapp.payment.model.Payment;
import com.snapp.superapp.payment.model.Wallet;
import com.snapp.superapp.payment.service.PaymentService;
import io.micrometer.core.instrument.Counter;
import io.micrometer.core.instrument.MeterRegistry;
import jakarta.validation.Valid;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.*;

import java.math.BigDecimal;
import java.util.List;

@RestController
@RequestMapping("/payment")
public class PaymentController {
    @Autowired
    private PaymentService paymentService;
    
    private final Counter paymentCounter;
    private final Counter refundCounter;
    
    public PaymentController(MeterRegistry registry) {
        this.paymentCounter = Counter.builder("payment_total")
                .description("Total number of payments")
                .register(registry);
        this.refundCounter = Counter.builder("payment_refund_total")
                .description("Total number of refunds")
                .register(registry);
    }
    
    @PostMapping("/process")
    public ResponseEntity<Payment> processPayment(@Valid @RequestBody PaymentRequest request) {
        paymentCounter.increment();
        return ResponseEntity.ok(paymentService.processPayment(request));
    }
    
    @PostMapping("/refund")
    public ResponseEntity<Payment> refund(@Valid @RequestBody RefundRequest request) {
        refundCounter.increment();
        return ResponseEntity.ok(paymentService.refund(request));
    }
    
    @GetMapping("/wallet/{userId}")
    public ResponseEntity<Wallet> getWallet(@PathVariable Long userId) {
        return ResponseEntity.ok(paymentService.getWallet(userId));
    }
    
    @PostMapping("/wallet/{userId}/topup")
    public ResponseEntity<Wallet> topUpWallet(
            @PathVariable Long userId,
            @RequestParam BigDecimal amount) {
        return ResponseEntity.ok(paymentService.topUpWallet(userId, amount));
    }
    
    @GetMapping("/history/{userId}")
    public ResponseEntity<List<Payment>> getPaymentHistory(@PathVariable Long userId) {
        return ResponseEntity.ok(paymentService.getUserPayments(userId));
    }
    
    @GetMapping("/health")
    public ResponseEntity<String> health() {
        return ResponseEntity.ok("OK");
    }
}

