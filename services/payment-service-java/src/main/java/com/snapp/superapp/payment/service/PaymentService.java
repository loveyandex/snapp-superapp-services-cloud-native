package com.snapp.superapp.payment.service;

import com.snapp.superapp.payment.dto.PaymentRequest;
import com.snapp.superapp.payment.dto.RefundRequest;
import com.snapp.superapp.payment.model.Payment;
import com.snapp.superapp.payment.model.PaymentStatus;
import com.snapp.superapp.payment.model.PaymentType;
import com.snapp.superapp.payment.model.Wallet;
import com.snapp.superapp.payment.repository.PaymentRepository;
import com.snapp.superapp.payment.repository.WalletRepository;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.kafka.core.KafkaTemplate;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;

import java.math.BigDecimal;
import java.util.List;
import java.util.UUID;

@Service
public class PaymentService {
    @Autowired
    private PaymentRepository paymentRepository;
    
    @Autowired
    private WalletRepository walletRepository;
    
    @Autowired
    private KafkaTemplate<String, String> kafkaTemplate;
    
    @Transactional
    public Payment processPayment(PaymentRequest request) {
        Payment payment = new Payment();
        payment.setUserId(request.getUserId());
        payment.setAmount(request.getAmount());
        payment.setOrderId(request.getOrderId());
        payment.setDescription(request.getDescription());
        payment.setType(PaymentType.valueOf(request.getType() != null ? request.getType().toUpperCase() : "WALLET"));
        payment.setStatus(PaymentStatus.PENDING);
        payment.setTransactionId(UUID.randomUUID().toString());
        
        try {
            if (payment.getType() == PaymentType.WALLET) {
                Wallet wallet = walletRepository.findByUserId(request.getUserId())
                        .orElseGet(() -> {
                            Wallet newWallet = new Wallet();
                            newWallet.setUserId(request.getUserId());
                            return walletRepository.save(newWallet);
                        });
                
                if (wallet.getBalance().compareTo(request.getAmount()) < 0) {
                    payment.setStatus(PaymentStatus.FAILED);
                    payment = paymentRepository.save(payment);
                    publishPaymentEvent(payment);
                    throw new RuntimeException("Insufficient wallet balance");
                }
                
                wallet.setBalance(wallet.getBalance().subtract(request.getAmount()));
                walletRepository.save(wallet);
            }
            
            payment.setStatus(PaymentStatus.COMPLETED);
            payment = paymentRepository.save(payment);
            publishPaymentEvent(payment);
            
            return payment;
        } catch (Exception e) {
            payment.setStatus(PaymentStatus.FAILED);
            payment = paymentRepository.save(payment);
            publishPaymentEvent(payment);
            throw e;
        }
    }
    
    @Transactional
    public Payment refund(RefundRequest request) {
        Payment payment = paymentRepository.findById(request.getPaymentId())
                .orElseThrow(() -> new RuntimeException("Payment not found"));
        
        if (payment.getStatus() != PaymentStatus.COMPLETED) {
            throw new RuntimeException("Only completed payments can be refunded");
        }
        
        payment.setStatus(PaymentStatus.REFUNDED);
        payment = paymentRepository.save(payment);
        
        if (payment.getType() == PaymentType.WALLET) {
            Wallet wallet = walletRepository.findByUserId(payment.getUserId())
                    .orElseThrow(() -> new RuntimeException("Wallet not found"));
            wallet.setBalance(wallet.getBalance().add(payment.getAmount()));
            walletRepository.save(wallet);
        }
        
        publishPaymentEvent(payment);
        return payment;
    }
    
    public Wallet getWallet(Long userId) {
        return walletRepository.findByUserId(userId)
                .orElseGet(() -> {
                    Wallet wallet = new Wallet();
                    wallet.setUserId(userId);
                    return walletRepository.save(wallet);
                });
    }
    
    public Wallet topUpWallet(Long userId, BigDecimal amount) {
        Wallet wallet = walletRepository.findByUserId(userId)
                .orElseGet(() -> {
                    Wallet newWallet = new Wallet();
                    newWallet.setUserId(userId);
                    return walletRepository.save(newWallet);
                });
        
        wallet.setBalance(wallet.getBalance().add(amount));
        return walletRepository.save(wallet);
    }
    
    public List<Payment> getUserPayments(Long userId) {
        return paymentRepository.findByUserId(userId);
    }
    
    private void publishPaymentEvent(Payment payment) {
        String event = String.format(
            "{\"paymentId\":%d,\"userId\":%d,\"amount\":%s,\"status\":\"%s\",\"type\":\"%s\",\"orderId\":\"%s\",\"transactionId\":\"%s\"}",
            payment.getId(),
            payment.getUserId(),
            payment.getAmount(),
            payment.getStatus(),
            payment.getType(),
            payment.getOrderId() != null ? payment.getOrderId() : "",
            payment.getTransactionId()
        );
        kafkaTemplate.send("payment_events", event);
    }
}

