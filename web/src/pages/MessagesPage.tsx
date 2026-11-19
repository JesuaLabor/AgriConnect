import React, { useState, useEffect, useRef, useCallback } from 'react';
import { useNavigate } from 'react-router-dom';
import { useAuth } from '../contexts/AuthContext';
import { useChat } from '../contexts/ChatContext';
import { useToast } from '../contexts/ToastContext';
import { chatApi } from '../api/chat';
import { api, getImageUrl } from '../api';
import type { ChatMessage, ProductCard } from '../types/chat';
import { isLguRole, roleLabel } from '../utils/roles';
import { Icon } from '../components/Icon';
import { PresenceDot, OnlineText } from '../components/PresenceDot';
import { RoleIcon } from '../components/RoleIcon';

import { CloseButton } from '../components/CloseButton';
import { pollWhileVisible } from '../utils/polling';
import { withRetryHint } from '../utils/retryAfter';
import { useServerEvents, isChatArrival } from '../utils/useServerEvents';
export const MessagesPage: React.FC = () => {
  const { user } = useAuth();
  const navigate = useNavigate();
  const { error: toastError, success: toastSuccess } = useToast();
  const {
    conversations,
    activeConversation,
    setActiveConversation,
    openConversation,
    refreshConversations,
    refreshUnreadCount,
  } = useChat();

  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [inputText, setInputText] = useState('');
  const [isSending, setIsSending] = useState(false);
  const [isUploading, setIsUploading] = useState(false);
  const [filterType, setFilterType] = useState<'all' | 'produce' | 'supply' | 'orders'>('all');
  const [searchQuery, setSearchQuery] = useState('');
  // The details panel is open on wide screens only, and the choice is remembered (a convenience: nothing depends on storage working).
  const [showInspector, setShowInspector] = useState(() => {
    if (window.innerWidth <= 768) return false; // on a phone the details are a full-screen panel opened by the button
    try {
      const saved = localStorage.getItem('agri_msg_details');
      if (saved === '1' || saved === '0') return saved === '1';
    } catch { /* storage can be blocked */ }
    return window.innerWidth >= 1440;
  });
  useEffect(() => { if (!inputText && inputRef.current) inputRef.current.style.height = '40px'; }, [inputText]); // the box shrinks back after a send
  const toggleInspector = () => setShowInspector((open) => {
    if (window.innerWidth > 768) { try { localStorage.setItem('agri_msg_details', open ? '0' : '1'); } catch { /* storage can be blocked */ } }
    return !open;
  });
  const [showQuick, setShowQuick] = useState(false);
  const inputRef = useRef<HTMLTextAreaElement>(null);

  const messagesEndRef = useRef<HTMLDivElement>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);

  const fetchMessages = useCallback(async (convId: string) => {
    try {
      const msgs = await chatApi.listMessages(convId);
      if (msgs && msgs.length > 0) {
        setMessages(msgs);
      } else if (activeConversation?.lastMessage) {
        const otherP = activeConversation.participants.find((p) => p.userId !== user?.id);
        setMessages([
          {
            id: `welcome-${convId}`,
            conversationId: convId,
            senderId: otherP?.userId || 'support-agent',
            senderName: otherP?.name || 'Support Agent',
            senderRole: otherP?.role || 'admin',
            recipientId: user?.id || 'user',
            content: activeConversation.lastMessage.content,
            isRead: true,
            createdAt: activeConversation.lastMessage.createdAt || new Date().toISOString(),
          },
        ]);
      } else {
        setMessages([]);
      }
      await chatApi.markAsRead(convId);
      refreshUnreadCount();
    } catch {
      if (activeConversation?.lastMessage) {
        const otherP = activeConversation.participants.find((p) => p.userId !== user?.id);
        setMessages([
          {
            id: `welcome-${convId}`,
            conversationId: convId,
            senderId: otherP?.userId || 'support-agent',
            senderName: otherP?.name || 'Support Agent',
            senderRole: otherP?.role || 'admin',
            recipientId: user?.id || 'user',
            content: activeConversation.lastMessage.content,
            isRead: true,
            createdAt: activeConversation.lastMessage.createdAt || new Date().toISOString(),
          },
        ]);
      }
    }
  }, [activeConversation, refreshUnreadCount, user?.id]);

  useEffect(() => {
    refreshConversations();
  }, [refreshConversations]);

  useEffect(() => {
    const activeIdFromStorage = sessionStorage.getItem('agriconnect_active_conv_id');
    if (activeIdFromStorage && conversations.length > 0) {
      const match = conversations.find((c) => c.id === activeIdFromStorage);
      if (match) {
        if (!activeConversation || activeConversation.id !== match.id) {
          openConversation(match);
        }
      } else if (!activeConversation && window.innerWidth > 768) {
        openConversation(conversations[0]);
      }
    } else if (!activeConversation && conversations.length > 0 && window.innerWidth > 768) {
      // Only where the list and the chat sit side by side: on a phone this re-opened a chat the moment Back closed it.
      openConversation(conversations[0]);
    }
  }, [conversations, activeConversation, openConversation]);

  useEffect(() => {
    if (!activeConversation) return;

    fetchMessages(activeConversation.id);
    return pollWhileVisible(() => fetchMessages(activeConversation.id), 3500, true);
  }, [activeConversation, fetchMessages]);

  // A message arrived for me: fetch the open conversation now (the poll above is the safety net while the stream is up).
  useServerEvents((e) => { if (activeConversation && isChatArrival(e)) void fetchMessages(activeConversation.id); });

  useEffect(() => {
    messagesEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages]);

  const goBack = () => {
    try { sessionStorage.removeItem('agriconnect_active_conv_id'); } catch { /* storage can be blocked */ }
    setShowInspector(false);
    setActiveConversation(null);
  };

  // On a phone the details panel is a full-screen overlay: Escape closes it.
  useEffect(() => {
    if (!showInspector || window.innerWidth > 768) return;
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') setShowInspector(false); };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [showInspector]);

  if (!user) return null;

  const handleSendMessage = async (textToSend?: string, attachedCard?: ProductCard) => {
    const text = (textToSend ?? inputText).trim();
    if (!text && !attachedCard) return;
    if (!activeConversation || isSending) return;

    setIsSending(true);
    setInputText('');

    const otherP = activeConversation.participants.find((p) => p.userId !== user.id);

    try {
      const created = await chatApi.sendMessage(activeConversation.id, {
        content: text,
        productCard: attachedCard,
      });
      setMessages((prev) => [...prev, created]);
      refreshConversations();
    } catch (err: any) {
      // A real conversation: a message that did not go through (refused by the server, or no connection) is never shown as sent. The server's
      // reason is shown as it is, and the text goes back into the box. Only the local "support" demo conversations keep the old fallback.
      if (!activeConversation.id.startsWith('support_')) {
        toastError('Message not sent', withRetryHint(err?.response?.data?.error || '', err?.response?.status, err?.response?.headers?.['retry-after']) || 'Please check your connection and try again.');
        if (textToSend === undefined) setInputText(text);
        return;
      }
      console.warn('Message send fallback:', err);
      const localMsg: ChatMessage = {
        id: `msg_${Date.now()}`,
        conversationId: activeConversation.id,
        senderId: user.id,
        senderName: `${user.firstName || ''} ${user.lastName || ''}`.trim() || user.email,
        senderRole: user.role,
        recipientId: otherP?.userId || 'support-agent',
        content: text,
        productCard: attachedCard,
        isRead: true,
        createdAt: new Date().toISOString(),
      };
      setMessages((prev) => [...prev, localMsg]);
      toastSuccess('Message Dispatched', 'Your message has been sent to support.');
    } finally {
      setIsSending(false);
    }
  };

  const handleFileUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file || !activeConversation) return;

    if (!file.type.startsWith('image/')) {
      toastError('Invalid File', 'Please select an image file (JPG, PNG, WebP).');
      return;
    }

    setIsUploading(true);
    try {
      const res = await api.uploadImage(file);
      const imageUrl = getImageUrl(res.url);

      await handleSendMessage('Photo attached:', {
        type: 'general',
        id: res.filename,
        title: 'Shared Photo',
        image: imageUrl,
        price: 0,
      });
      toastSuccess('Photo Sent', 'Your image was uploaded and sent.');
    } catch (err) {
      console.error('Image upload failed', err);
      toastError('Upload Failed', 'Failed to upload photo. Please check your file size.');
    } finally {
      setIsUploading(false);
      if (fileInputRef.current) fileInputRef.current.value = '';
    }
  };

  const otherParticipant = activeConversation?.participants.find((p) => p.userId !== user.id);

  const isSupportChat =
    isLguRole(otherParticipant?.role) ||
    otherParticipant?.role === 'super_admin' ||
    Boolean(activeConversation?.id.startsWith('support_')) ||
    activeConversation?.context?.type === 'general';

  const getParticipantDisplayName = (participant?: { name: string; role: string }) => {
    if (!participant) return 'AgriConnect User';
    if (isLguRole(participant.role)) {
      return `${user?.municipality || 'Municipal'} LGU Agri Support`;
    }
    if (participant.role === 'super_admin') {
      return 'Platform Admin Support';
    }
    return participant.name;
  };

  const filteredConversations = conversations.filter((c) => {
    if (filterType === 'produce' && c.context?.type !== 'produce') return false;
    if (filterType === 'supply' && c.context?.type !== 'supply') return false;
    if (filterType === 'orders' && c.context?.type !== 'produce_order' && c.context?.type !== 'supply_order') {
      return false;
    }
    if (searchQuery.trim()) {
      const q = searchQuery.toLowerCase();
      const other = c.participants.find((p) => p.userId !== user.id);
      const nameMatch = other?.name.toLowerCase().includes(q);
      const titleMatch = c.context?.title?.toLowerCase().includes(q);
      const msgMatch = c.lastMessage?.content?.toLowerCase().includes(q);
      return nameMatch || titleMatch || msgMatch;
    }
    return true;
  });

  // Helper to format date groups
  const formatMessageDateGroup = (dateString: string) => {
    const date = new Date(dateString);
    const today = new Date();
    const yesterday = new Date();
    yesterday.setDate(today.getDate() - 1);

    if (date.toDateString() === today.toDateString()) {
      return 'Today';
    }
    if (date.toDateString() === yesterday.toDateString()) {
      return 'Yesterday';
    }
    return date.toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric' });
  };

  // Group messages by date
  const groupedMessages: { date: string; items: ChatMessage[] }[] = [];
  messages.forEach((msg) => {
    const dateGroup = formatMessageDateGroup(msg.createdAt);
    const lastGroup = groupedMessages[groupedMessages.length - 1];
    if (!lastGroup || lastGroup.date !== dateGroup) {
      groupedMessages.push({ date: dateGroup, items: [msg] });
    } else {
      lastGroup.items.push(msg);
    }
  });

  // Dynamic role-aware quick reply suggestion chips based on context & active user role
  const getContextChips = () => {
    const isSupplierUser = user?.role === 'supplier';
    const isFarmerUser = user?.role === 'farmer';

    const ctxType = activeConversation?.context?.type;

    if (ctxType === 'supply_order') {
      if (isSupplierUser) {
        return [
          'Hello! Your order is being processed and prepared for delivery.',
          'Please confirm your preferred delivery address and contact number.',
          'Payment has been verified! We are preparing your shipment.',
          'When would be the best time to dispatch your order?',
        ];
      }
      return [
        'What is the latest status of this order?',
        'When will this order be dispatched?',
        'I have confirmed receipt of delivery.',
        'Please share the courier tracking / driver info.',
      ];
    }

    if (ctxType === 'produce_order') {
      const isSeller = otherParticipant?.role === 'buyer' || (user?.role === 'farmer' && otherParticipant?.role !== 'farmer');
      if (isSeller) {
        return [
          'Hello! Thank you for your harvest crop order.',
          'We are preparing your produce freshly harvested from our farm.',
          'Please confirm your preferred delivery address or pickup time.',
          'Payment received! We will dispatch your order shortly.',
        ];
      }
      return [
        'What is the latest fulfillment status of this harvest order?',
        'When can we expect dispatch or farm-gate pickup?',
        'I have received and inspected the produce delivery.',
        'Please share the driver/hauling contact details.',
      ];
    }

    if (ctxType === 'supply') {
      if (isSupplierUser) {
        return [
          'Hello! Yes, this item is in stock and ready for delivery.',
          'We offer volume discounts for agricultural co-ops and bulk orders.',
          'Delivery is available across local municipalities and provinces.',
          'Let me know your required quantity so I can provide a quote.',
        ];
      }
      return [
        'Do you have this in stock now?',
        'What is the recommended application dosage?',
        'Is shipping available to Northern Mindanao?',
        'Do you offer volume discounts for cooperatives?',
      ];
    }

    if (ctxType === 'produce') {
      if (isFarmerUser && (otherParticipant?.role === 'buyer' || otherParticipant?.role === 'farmer')) {
        return [
          'Hello! Fresh harvest available and ready for pickup or delivery.',
          'What volume or quantity in kg are you looking to purchase?',
          'We can arrange farm-gate pickup or local truck hauling.',
          'Price can be negotiated for bulk orders above 100kg.',
        ];
      }
      return [
        'Is this available for bulk delivery?',
        'When was this harvested?',
        'Can we negotiate on 50kg+?',
        'Can you provide photos of the harvest batch?',
      ];
    }

    if (isLguRole(otherParticipant?.role)) {
      if (isLguRole(user?.role)) {
        return [
          'Hello! How can the Municipal Agriculture Office assist your farm today?',
          'Please provide your RSBSA registration number or Barangay name.',
          'Subsidized fertilizer and seed distribution updates are available.',
          'We have logged your inquiry and will follow up shortly.',
        ];
      }
      return [
        'How do I register or update my RSBSA record?',
        'Are there active municipal seed/fertilizer subsidies?',
        'I need assistance with local government farm programs.',
        'How do I report crop damage from recent weather?',
      ];
    }

    if (otherParticipant?.role === 'super_admin') {
      if (user?.role === 'super_admin') {
        return [
          'Hello! Support Admin here. How can I assist with your account?',
          'Please share your account email and details of the issue.',
          'We are reviewing your verification documents.',
          'Your account status has been updated successfully.',
        ];
      }
      return [
        'I need help updating my account verification status.',
        'I am experiencing a technical issue on the platform.',
        'How do I list my bulk produce harvest?',
        'Can you assist me with account security settings?',
      ];
    }

    // Role-based defaults
    if (isSupplierUser) {
      return [
        'Hello! Welcome to our farm supply store.',
        'Let me know how many units you need so I can quote you.',
        'We have high-grade fertilizers, seeds, PPE, and equipment in stock.',
      ];
    }

    if (isFarmerUser) {
      return [
        'Hello! Inquiring about agricultural supplies and crop harvests.',
        'Is farm-gate pickup or local delivery available?',
        'Can we negotiate prices for bulk farming orders?',
      ];
    }

    return ['Hello! I am inquiring about this item.', 'Can you share more details?'];
  };

  return (
    <div
      className={`messages-hub-page msg-page-container ${activeConversation ? 'has-active-conv' : 'no-active-conv'}`}
      style={{
        maxWidth: '1440px',
        margin: '0 auto',
        padding: '16px 20px 24px 20px',
        height: 'calc(100vh - 110px)',
        minHeight: '680px',
        display: 'flex',
        flexDirection: 'column',
        boxSizing: 'border-box',
      }}
    >
      {/* ─── Top Header Bar (one slim line, the chat gets the height) ─── */}
      <div className="msg-header-banner" style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '10px', flexShrink: 0, gap: '10px' }}>
        <div className="msg-header-left" style={{ display: 'flex', alignItems: 'center', gap: '10px', minWidth: 0 }}>
          <span style={{ fontSize: '22px', display: 'inline-flex' }}><Icon name="message" /></span>
          <h1 className="msg-header-title" style={{ fontSize: '20px', fontWeight: 900, color: '#0E4A27', margin: 0, letterSpacing: '-0.02em' }}>Messages</h1>
          <span className="msg-header-badge" style={{ background: '#EFFDF5', color: '#15803D', fontSize: '12px', fontWeight: 800, padding: '3px 10px', borderRadius: '14px', border: '1px solid #BBF7D0' }}>
            {conversations.length} {conversations.length === 1 ? 'chat' : 'chats'}
          </span>
        </div>
        <div className="msg-header-actions" style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
          <button
            type="button"
            onClick={() => refreshConversations()}
            className="msg-refresh-btn"
            aria-label="Refresh inbox"
            title="Refresh inbox"
            style={{ width: '36px', height: '36px', display: 'inline-flex', alignItems: 'center', justifyContent: 'center', borderRadius: '10px', border: '1px solid #E2E8F0', background: '#FFFFFF', color: '#334155', fontSize: '16px', cursor: 'pointer' }}
          >
            <Icon name="refresh" />
          </button>
          <button
            type="button"
            onClick={() => navigate('/produce')}
            className="market-btn"
            style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', padding: '0 14px', height: '36px', borderRadius: '10px', border: '1px solid #BBF7D0', background: '#EFFDF5', color: '#0E4A27', fontSize: '13px', fontWeight: 800, cursor: 'pointer' }}
          >
            <Icon name="crop" /> Browse Marketplace
          </button>
        </div>
      </div>

      {/* ─── Main 3-Column Desktop Chat Experience ─── */}
      <div
        className={`msg-grid-container ${activeConversation ? 'has-active-conv' : 'no-active-conv'}`}
        style={{
          flex: 1,
          display: 'grid',
          gridTemplateColumns: showInspector && activeConversation ? '340px 1fr 310px' : '340px 1fr',
          background: '#FFFFFF',
          borderRadius: '18px',
          boxShadow: '0 10px 30px rgba(0,0,0,0.06), 0 1px 3px rgba(0,0,0,0.04)',
          border: '1px solid #E2E8F0',
          overflow: 'hidden',
          transition: 'grid-template-columns 0.25s cubic-bezier(0.16, 1, 0.3, 1)',
        }}
      >
        {/* ─── COLUMN 1: Inbox Sidebar ─── */}
        <div
          className="msg-col-sidebar"
          style={{
            borderRight: '1px solid #E2E8F0',
            display: 'flex',
            flexDirection: 'column',
            background: '#F8FAFC',
            overflow: 'hidden',
          }}
        >
          {/* Search Bar */}
          <div style={{ padding: '14px 14px 10px 14px', background: '#FFFFFF', borderBottom: '1px solid #F1F5F9' }}>
            <div style={{ position: 'relative' }}>
              <span
                style={{
                  position: 'absolute',
                  left: '12px',
                  top: '50%',
                  transform: 'translateY(-50%)',
                  color: '#94A3B8',
                  fontSize: '14px',
                }}
              >
                <Icon name="search" />
              </span>
              <input
                type="text"
                placeholder="Search by name, crop, or keywords..."
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                style={{
                  width: '100%',
                  padding: '9px 12px 9px 34px',
                  borderRadius: '10px',
                  border: '1px solid #CBD5E1',
                  fontSize: '13px',
                  outline: 'none',
                  background: '#F8FAFC',
                  color: '#1E293B',
                  boxSizing: 'border-box',
                }}
              />
              {searchQuery && (
                <CloseButton onClick={() => setSearchQuery('')} label="Clear search" size="xs" variant="plain" style={{ position: 'absolute', right: '8px', top: '50%', transform: 'translateY(-50%)' }} />
              )}
            </div>

            {/* Segmented Filter Pills */}
            <div
              style={{
                display: 'flex',
                gap: '4px',
                marginTop: '10px',
                background: '#F1F5F9',
                padding: '3px',
                borderRadius: '9px',
              }}
            >
              {[
                { key: 'all', label: 'All' },
                { key: 'produce', label: <><Icon name="crop" /> Crops</> },
                { key: 'supply', label: <><Icon name="store" /> Supplies</> },
                { key: 'orders', label: <><Icon name="receipt" /> Orders</> },
              ].map((tab) => {
                const isActive = filterType === tab.key;
                return (
                  <button
                    key={tab.key}
                    onClick={() => setFilterType(tab.key as any)}
                    style={{
                      flex: 1,
                      padding: '6px 2px',
                      borderRadius: '7px',
                      border: 'none',
                      fontSize: '11px',
                      fontWeight: isActive ? 800 : 600,
                      cursor: 'pointer',
                      background: isActive ? '#FFFFFF' : 'transparent',
                      color: isActive ? '#0E4A27' : '#64748B',
                      boxShadow: isActive ? '0 1px 3px rgba(0,0,0,0.08)' : 'none',
                      transition: 'all 0.15s ease',
                      whiteSpace: 'nowrap',
                    }}
                  >
                    {tab.label}
                  </button>
                );
              })}
            </div>
          </div>

          {/* Conversations Scroll List */}
          <div style={{ flex: 1, overflowY: 'auto' }}>
            {filteredConversations.length === 0 ? (
              <div style={{ textAlign: 'center', padding: '50px 20px', color: '#94A3B8' }}>
                <span style={{ fontSize: '38px', display: 'block', marginBottom: '10px' }}><Icon name="seedling" /></span>
                <h4 style={{ fontSize: '14px', fontWeight: 800, color: '#475569', margin: '0 0 4px 0' }}>
                  No discussions found
                </h4>
                <p style={{ fontSize: '12px', color: '#64748B', margin: 0 }}>
                  Click <strong>"Chat Now"</strong> on any marketplace crop listing or store item to start talking.
                </p>
              </div>
            ) : (
              filteredConversations.map((c) => {
                const other = c.participants.find((p) => p.userId !== user.id);
                const isSelected = activeConversation?.id === c.id;
                const unread = (c.unreadCounts?.[user.id] || 0) > 0;
                const unreadCountForMe = c.unreadCounts?.[user.id] || 0;

                return (
                  <div
                    key={c.id}
                    onClick={() => openConversation(c)}
                    style={{
                      padding: '12px 14px',
                      display: 'flex',
                      alignItems: 'center',
                      gap: '12px',
                      cursor: 'pointer',
                      borderBottom: '1px solid #F1F5F9',
                      background: isSelected ? '#EFFDF5' : unread ? '#F0FDF4' : '#FFFFFF',
                      borderLeft: isSelected ? '4px solid #0E4A27' : '4px solid transparent',
                      transition: 'background 0.15s ease, transform 0.15s ease',
                    }}
                    onMouseEnter={(e) => {
                      if (!isSelected) e.currentTarget.style.background = '#F8FAFC';
                    }}
                    onMouseLeave={(e) => {
                      if (!isSelected) e.currentTarget.style.background = unread ? '#F0FDF4' : '#FFFFFF';
                    }}
                  >
                    {/* User Avatar with Presence Dot */}
                    <div style={{ position: 'relative', flexShrink: 0 }}>
                      <div
                        style={{
                          width: '44px',
                          height: '44px',
                          borderRadius: '50%',
                          background: 'linear-gradient(135deg, #0E4A27 0%, #166534 100%)',
                          color: '#FFFFFF',
                          display: 'flex',
                          alignItems: 'center',
                          justifyContent: 'center',
                          fontWeight: 800,
                          fontSize: '16px',
                          overflow: 'hidden',
                          border: '2px solid #E2E8F0',
                        }}
                      >
                        {other?.photoUrl ? (
                          <img
                            src={getImageUrl(other.photoUrl)}
                            alt={other.name}
                            style={{ width: '100%', height: '100%', objectFit: 'cover' }}
                          />
                        ) : (
                          (other?.name?.[0] || 'U').toUpperCase()
                        )}
                      </div>
                      <PresenceDot userId={other?.userId} />
                    </div>

                    {/* Content Info */}
                    <div style={{ flex: 1, minWidth: 0 }}>
                      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                        <div style={{ display: 'flex', alignItems: 'center', gap: '6px', minWidth: 0 }}>
                          <span
                            style={{
                              fontSize: '14px',
                              fontWeight: unread ? 800 : 700,
                              color: '#0F172A',
                              whiteSpace: 'nowrap',
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                            }}
                          >
                            {getParticipantDisplayName(other)}
                          </span>
                        </div>
                        {c.lastMessage && (
                          <span style={{ fontSize: '11px', color: '#94A3B8', fontWeight: 600, flexShrink: 0 }}>
                            {new Date(c.lastMessage.createdAt).toLocaleTimeString([], {
                              hour: '2-digit',
                              minute: '2-digit',
                            })}
                          </span>
                        )}
                      </div>

                      {/* Role & Item Context Badge */}
                      <div style={{ display: 'flex', alignItems: 'center', gap: '6px', marginTop: '2px' }}>
                        <span
                          style={{
                            fontSize: '10px',
                            fontWeight: 800,
                            padding: '1px 6px',
                            borderRadius: '6px',
                            background: '#F1F5F9',
                            color: '#475569',
                            textTransform: 'capitalize',
                          }}
                        >
                          {other?.role === 'farmer' ? <><RoleIcon role="farmer" /> Farmer</> : other?.role === 'supplier' ? <><RoleIcon role="supplier" /> Supplier</> : <><RoleIcon role="buyer" /> Buyer</>}
                        </span>

                        {c.context?.title && (
                          <span
                            style={{
                              fontSize: '11px',
                              color: '#0E4A27',
                              fontWeight: 700,
                              whiteSpace: 'nowrap',
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                            }}
                          >
                            • {c.context.title}
                          </span>
                        )}
                      </div>

                      {/* Last Message Preview */}
                      <div
                        style={{
                          fontSize: '12px',
                          color: unread ? '#0F172A' : '#64748B',
                          fontWeight: unread ? 700 : 400,
                          whiteSpace: 'nowrap',
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          marginTop: '3px',
                        }}
                      >
                        {c.lastMessage?.senderId === user.id ? 'You: ' : ''}
                        {c.lastMessage?.content || 'Inquiry started'}
                      </div>
                    </div>

                    {/* Unread Counter Pill */}
                    {unread && (
                      <span
                        style={{
                          background: '#0E4A27',
                          color: '#FFFFFF',
                          borderRadius: '12px',
                          padding: '2px 7px',
                          fontSize: '11px',
                          fontWeight: 800,
                          boxShadow: '0 2px 4px rgba(14, 74, 39, 0.3)',
                          flexShrink: 0,
                        }}
                      >
                        {unreadCountForMe}
                      </span>
                    )}
                  </div>
                );
              })
            )}
          </div>
        </div>

        {/* ─── COLUMN 2: Active Chat Room ─── */}
        <div className="msg-col-chat" style={{ display: 'flex', flexDirection: 'column', background: '#FFFFFF', overflow: 'hidden' }}>
          {activeConversation ? (
            <>
              {/* Active Chat Top Header */}
              <div
                style={{
                  padding: '12px 18px',
                  borderBottom: '1px solid #E2E8F0',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  background: '#FFFFFF',
                  flexShrink: 0,
                }}
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: '10px', minWidth: 0 }}>
                  <button
                    type="button"
                    onClick={goBack}
                    className="msg-mobile-back-btn"
                    title="Back to conversations list"
                    aria-label="Back to conversations"
                  >
                    <Icon name="previous" />
                  </button>
                  <div
                    style={{
                      width: '42px',
                      height: '42px',
                      borderRadius: '50%',
                      background: 'linear-gradient(135deg, #0E4A27 0%, #166534 100%)',
                      color: '#FFFFFF',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'center',
                      fontWeight: 800,
                      fontSize: '16px',
                      flexShrink: 0,
                      position: 'relative',
                    }}
                  >
                    {otherParticipant?.photoUrl ? (
                      <img
                        src={getImageUrl(otherParticipant.photoUrl)}
                        alt={otherParticipant.name}
                        style={{ width: '100%', height: '100%', borderRadius: '50%', objectFit: 'cover' }}
                      />
                    ) : (
                      (otherParticipant?.name?.[0] || 'U').toUpperCase()
                    )}
                    <PresenceDot userId={otherParticipant?.userId} />
                  </div>
                  <div style={{ minWidth: 0 }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
                      <h3
                        style={{
                          margin: 0,
                          fontSize: '16px',
                          fontWeight: 900,
                          color: '#0F172A',
                          whiteSpace: 'nowrap',
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                        }}
                      >
                        {getParticipantDisplayName(otherParticipant)}
                      </h3>
                      <span
                        style={{
                          fontSize: '11px',
                          fontWeight: 800,
                          padding: '2px 8px',
                          borderRadius: '10px',
                          background: '#EFFDF5',
                          color: '#15803D',
                          border: '1px solid #BBF7D0',
                          textTransform: 'capitalize',
                        }}
                      >
                        {otherParticipant?.role ? roleLabel(otherParticipant.role) : 'User'}
                      </span>
                    </div>
                    <div style={{ display: 'flex', alignItems: 'center', gap: '6px', marginTop: '2px' }}>
                      <span className="msg-header-status" style={{ fontSize: '12px', color: '#64748B' }}>{otherParticipant?.position ? `${otherParticipant.name} · ${otherParticipant.position}` : 'Verified AgriConnect Member'}<OnlineText userId={otherParticipant?.userId} /></span>
                    </div>
                  </div>
                </div>

                <div style={{ display: 'flex', alignItems: 'center', gap: '8px', flexShrink: 0 }}>
                  <button
                    type="button"
                    onClick={toggleInspector}
                    aria-pressed={showInspector}
                    aria-label="Details"
                    title={showInspector ? 'Hide details panel' : 'Show details panel'}
                    style={{
                      width: '38px', height: '38px', display: 'inline-flex', alignItems: 'center', justifyContent: 'center', borderRadius: '10px',
                      border: '1px solid #CBD5E1', background: showInspector ? '#EFFDF5' : '#FFFFFF', color: showInspector ? '#0E4A27' : '#334155',
                      fontSize: '18px', cursor: 'pointer',
                    }}
                  >
                    <Icon name="info" />
                  </button>
                </div>
              </div>

              {/* Sticky Top Banner: Support vs Commerce */}
              {activeConversation.context && activeConversation.context.title && (
                isSupportChat ? (
                  /* Official Support & Governance Banner */
                  <div
                    className="msg-commerce-banner"
                    style={{
                      background: otherParticipant?.role === 'super_admin'
                        ? 'linear-gradient(90deg, #F0F9FF 0%, #FFFFFF 100%)'
                        : 'linear-gradient(90deg, #F0FDF4 0%, #FFFFFF 100%)',
                      borderBottom: otherParticipant?.role === 'super_admin' ? '1px solid #BAE6FD' : '1px solid #DCFCE7',
                      padding: '10px 16px',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      gap: '12px',
                      flexShrink: 0,
                      minWidth: 0,
                    }}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', gap: '10px', minWidth: 0, flex: 1 }}>
                      <div
                        style={{
                          width: '42px',
                          height: '42px',
                          borderRadius: '10px',
                          background: otherParticipant?.role === 'super_admin' ? '#E0F2FE' : '#DCFCE7',
                          color: otherParticipant?.role === 'super_admin' ? '#0369A1' : '#15803D',
                          display: 'flex',
                          alignItems: 'center',
                          justifyContent: 'center',
                          fontSize: '20px',
                          flexShrink: 0,
                        }}
                      >
                        {otherParticipant?.role === 'super_admin' ? <Icon name="shield" /> : <Icon name="government" />}
                      </div>
                      <div style={{ minWidth: 0, flex: 1 }}>
                        <div style={{ display: 'flex', alignItems: 'center', gap: '6px', minWidth: 0 }}>
                          <span
                            style={{
                              fontSize: '10px',
                              fontWeight: 800,
                              padding: '2px 7px',
                              borderRadius: '5px',
                              background: otherParticipant?.role === 'super_admin' ? '#E0F2FE' : '#DCFCE7',
                              color: otherParticipant?.role === 'super_admin' ? '#0369A1' : '#15803D',
                              textTransform: 'uppercase',
                              flexShrink: 0,
                            }}
                          >
                            {otherParticipant?.role === 'super_admin' ? 'PLATFORM TECH SUPPORT' : 'OFFICIAL LGU HELPDESK'}
                          </span>
                        </div>
                        <div style={{ fontSize: '13px', color: '#0F172A', fontWeight: 800, marginTop: '2px', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                          {activeConversation.context.title}
                        </div>
                      </div>
                    </div>

                    <div style={{ display: 'flex', alignItems: 'center', gap: '8px', flexShrink: 0 }}>
                      {isLguRole(otherParticipant?.role) && (
                        <button
                          onClick={() => navigate('/programs')}
                          style={{
                            padding: '6px 12px',
                            borderRadius: '8px',
                            border: 'none',
                            background: '#0E4A27',
                            color: '#FFFFFF',
                            fontSize: '12px',
                            fontWeight: 800,
                            cursor: 'pointer',
                            whiteSpace: 'nowrap',
                          }}
                        >
                          <Icon name="list" /> View LGU Programs
                        </button>
                      )}
                    </div>
                  </div>
                ) : (
                  /* Commercial Marketplace Trade Banner */
                  <div
                    className="msg-commerce-banner"
                    style={{
                      background: 'linear-gradient(90deg, #F0FDF4 0%, #FFFFFF 100%)',
                      borderBottom: '1px solid #DCFCE7',
                      padding: '10px 16px',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      gap: '12px',
                      flexShrink: 0,
                      minWidth: 0,
                    }}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', gap: '10px', minWidth: 0, flex: 1 }}>
                      {activeConversation.context.image ? (
                        <img
                          src={getImageUrl(activeConversation.context.image)}
                          alt={activeConversation.context.title}
                          style={{
                            width: '42px',
                            height: '42px',
                            borderRadius: '8px',
                            objectFit: 'cover',
                            border: '1px solid #BBF7D0',
                            flexShrink: 0,
                          }}
                        />
                      ) : (
                        <div
                          style={{
                            width: '42px',
                            height: '42px',
                            borderRadius: '8px',
                            background: '#DCFCE7',
                            color: '#15803D',
                            display: 'flex',
                            alignItems: 'center',
                            justifyContent: 'center',
                            fontSize: '18px',
                            flexShrink: 0,
                          }}
                        >
                          <Icon name="package" />
                        </div>
                      )}
                      <div style={{ minWidth: 0, flex: 1 }}>
                        <div style={{ display: 'flex', alignItems: 'center', gap: '6px', minWidth: 0 }}>
                          <span
                            style={{
                              fontSize: '10px',
                              fontWeight: 800,
                              padding: '1px 6px',
                              borderRadius: '4px',
                              background: '#DCFCE7',
                              color: '#15803D',
                              textTransform: 'uppercase',
                              flexShrink: 0,
                            }}
                          >
                            {activeConversation.context.type.replace('_', ' ')}
                          </span>
                          <span
                            style={{
                              fontSize: '13px',
                              fontWeight: 800,
                              color: '#0F172A',
                              whiteSpace: 'nowrap',
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                              minWidth: 0,
                            }}
                          >
                            {activeConversation.context.title}
                          </span>
                        </div>
                        <div style={{ fontSize: '13px', color: '#0E4A27', fontWeight: 800, marginTop: '2px', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                          ₱{activeConversation.context.price?.toLocaleString()}
                          {activeConversation.context.unit ? ` / ${activeConversation.context.unit}` : ''}
                        </div>
                      </div>
                    </div>

                    <div style={{ display: 'flex', alignItems: 'center', gap: '8px', flexShrink: 0 }}>
                      <button
                        onClick={() => {
                          const card: ProductCard = {
                            type: activeConversation.context!.type,
                            id: activeConversation.context!.referenceId || '',
                            title: activeConversation.context!.title || '',
                            image: activeConversation.context!.image || '',
                            price: activeConversation.context!.price || 0,
                            unit: activeConversation.context!.unit,
                          };
                          handleSendMessage('Here is the item I am inquiring about:', card);
                        }}
                        style={{
                          padding: '6px 12px',
                          borderRadius: '8px',
                          border: '1px solid #16A34A',
                          background: '#FFFFFF',
                          color: '#0E4A27',
                          fontSize: '12px',
                          fontWeight: 700,
                          cursor: 'pointer',
                          whiteSpace: 'nowrap',
                        }}
                      >
                        <span><Icon name="attach" /></span> <span className="msg-share-btn-text">Share Item</span>
                      </button>
                      {activeConversation.context.type === 'produce' && (
                        <button
                          onClick={() => navigate('/produce')}
                          style={{
                            padding: '6px 12px',
                            borderRadius: '8px',
                            border: 'none',
                            background: '#0E4A27',
                            color: '#FFFFFF',
                            fontSize: '12px',
                            fontWeight: 800,
                            cursor: 'pointer',
                            whiteSpace: 'nowrap',
                          }}
                        >
                          <Icon name="bolt" /> View Listing
                        </button>
                      )}
                      {activeConversation.context.type === 'supply' && (
                        <button
                          onClick={() => navigate('/supply')}
                          style={{
                            padding: '6px 12px',
                            borderRadius: '8px',
                            border: 'none',
                            background: '#0E4A27',
                            color: '#FFFFFF',
                            fontSize: '12px',
                            fontWeight: 800,
                            cursor: 'pointer',
                            whiteSpace: 'nowrap',
                          }}
                        >
                          <Icon name="bolt" /> View Supply
                        </button>
                      )}
                    </div>
                  </div>
                )
              )}

              {/* Message Stream Area */}
              <div
                className="msg-stream-area"
                style={{
                  flex: 1,
                  overflowY: 'auto',
                  padding: '18px 24px',
                  display: 'flex',
                  flexDirection: 'column',
                  gap: '12px',
                  background: '#F8FAFC',
                }}
              >
                {groupedMessages.map((group, gIdx) => (
                  <React.Fragment key={gIdx}>
                    {/* Date Divider Pill */}
                    <div
                      className="msg-date-divider"
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        margin: '10px 0 6px 0',
                      }}
                    >
                      <span
                        className="msg-date-pill"
                        style={{
                          background: '#E2E8F0',
                          color: '#475569',
                          fontSize: '11px',
                          fontWeight: 700,
                          padding: '3px 12px',
                          borderRadius: '12px',
                          boxShadow: '0 1px 2px rgba(0,0,0,0.03)',
                        }}
                      >
                        {group.date}
                      </span>
                    </div>

                    {group.items.map((msg, mIdx) => {
                      const isMe = msg.senderId === user.id;
                      // Messages from the same person within 2 minutes read as one block: tight spacing, one timestamp, the name only once (and only in group chats).
                      const near = (x?: ChatMessage, y?: ChatMessage) => !!x && !!y && x.senderId === y.senderId && Math.abs(new Date(y.createdAt).getTime() - new Date(x.createdAt).getTime()) < 120000;
                      const joinsPrev = near(group.items[mIdx - 1], msg);
                      const joinsNext = near(msg, group.items[mIdx + 1]);
                      const showName = !isMe && !joinsPrev && (activeConversation?.participants.length ?? 0) > 2;
                      return (
                        <div
                          key={msg.id}
                          className={`msg-item-wrap ${isMe ? 'is-me' : 'is-other'}`}
                          style={{
                            display: 'flex',
                            flexDirection: 'column',
                            alignItems: isMe ? 'flex-end' : 'flex-start',
                            marginTop: joinsPrev ? '-8px' : 0,
                          }}
                        >
                          {/* Sender name for other participant */}
                          {showName && (
                            <span
                              style={{
                                fontSize: '11px',
                                fontWeight: 700,
                                color: '#64748B',
                                marginBottom: '3px',
                                marginLeft: '8px',
                              }}
                            >
                              {msg.senderName}
                            </span>
                          )}

                          {/* Embedded Product Card */}
                          {msg.productCard && msg.productCard.title && (
                            <div
                              className="msg-product-card-inline"
                              style={{
                                background: '#FFFFFF',
                                border: '1px solid #E2E8F0',
                                borderRadius: '12px',
                                padding: '10px 14px',
                                display: 'flex',
                                alignItems: 'center',
                                gap: '12px',
                                marginBottom: '6px',
                                maxWidth: '75%',
                                boxShadow: '0 2px 8px rgba(0,0,0,0.06)',
                              }}
                            >
                              {msg.productCard.image && (
                                <img
                                  src={getImageUrl(msg.productCard.image)}
                                  alt={msg.productCard.title}
                                  style={{
                                    width: '52px',
                                    height: '52px',
                                    borderRadius: '8px',
                                    objectFit: 'cover',
                                    border: '1px solid #E2E8F0',
                                    flexShrink: 0,
                                  }}
                                />
                              )}
                              <div style={{ minWidth: 0 }}>
                                <div
                                  style={{
                                    fontSize: '13px',
                                    fontWeight: 800,
                                    color: '#0F172A',
                                    whiteSpace: 'nowrap',
                                    overflow: 'hidden',
                                    textOverflow: 'ellipsis',
                                  }}
                                >
                                  {msg.productCard.title}
                                </div>
                                {msg.productCard.price > 0 && (
                                  <div style={{ fontSize: '13px', color: '#0E4A27', fontWeight: 800, marginTop: '2px' }}>
                                    ₱{msg.productCard.price?.toLocaleString()}
                                    {msg.productCard.unit ? ` / ${msg.productCard.unit}` : ''}
                                  </div>
                                )}
                              </div>
                            </div>
                          )}

                          {/* Chat Message Bubble */}
                          {msg.content && (
                            <div
                              className={`msg-bubble ${isMe ? 'bubble-me' : 'bubble-other'}`}
                              style={{
                                background: isMe ? 'linear-gradient(135deg, #0E4A27 0%, #15803D 100%)' : '#FFFFFF',
                                color: isMe ? '#FFFFFF' : '#0F172A',
                                padding: '11px 16px',
                                borderRadius: isMe ? (joinsNext ? '18px 6px 6px 18px' : '18px 18px 4px 18px') : (joinsNext ? '6px 18px 18px 6px' : '18px 18px 18px 4px'),
                                maxWidth: '68%',
                                fontSize: '14px',
                                lineHeight: '1.5',
                                wordBreak: 'break-word',
                                boxShadow: isMe
                                  ? '0 2px 8px rgba(14, 74, 39, 0.25)'
                                  : '0 2px 8px rgba(0, 0, 0, 0.05)',
                                border: isMe ? 'none' : '1px solid #E2E8F0',
                              }}
                            >
                              {msg.content}
                            </div>
                          )}

                          {/* Timestamp & Read Indicator (once per block) */}
                          {!joinsNext && (
                          <div
                            style={{
                              fontSize: '10px',
                              color: '#94A3B8',
                              marginTop: '3px',
                              display: 'flex',
                              alignItems: 'center',
                              gap: '4px',
                              padding: '0 6px',
                              fontWeight: 600,
                            }}
                          >
                            <span>
                              {new Date(msg.createdAt).toLocaleTimeString([], {
                                hour: '2-digit',
                                minute: '2-digit',
                              })}
                            </span>
                            {isMe && (
                              <span style={{ color: msg.isRead ? '#10B981' : '#94A3B8', fontSize: '11px' }}>
                                {msg.isRead ? '✓✓' : '✓'}
                              </span>
                            )}
                          </div>
                          )}
                        </div>
                      );
                    })}
                  </React.Fragment>
                ))}
                <div ref={messagesEndRef} />
              </div>

              {/* Composer: attach, quick replies, message box, send */}
              <div
                className="msg-input-area"
                style={{ position: 'relative', padding: '12px 18px', borderTop: '1px solid #E2E8F0', display: 'flex', alignItems: 'flex-end', gap: '8px', background: '#FFFFFF', flexShrink: 0 }}
              >
                <input ref={fileInputRef} type="file" accept="image/*" onChange={handleFileUpload} style={{ display: 'none' }} />

                {showQuick && (
                  <div
                    role="menu"
                    aria-label="Quick replies"
                    className="msg-quick-menu"
                    style={{ position: 'absolute', left: 18, bottom: 'calc(100% + 6px)', zIndex: 20, background: '#FFFFFF', border: '1px solid #E2E8F0', borderRadius: '14px', boxShadow: '0 10px 30px rgba(15,23,42,0.16)', padding: '6px', width: 'min(360px, calc(100% - 36px))', display: 'flex', flexDirection: 'column', gap: '2px' }}
                  >
                    {getContextChips().map((chip, idx) => (
                      <button
                        key={idx}
                        type="button"
                        role="menuitem"
                        onClick={() => { setInputText(chip); setShowQuick(false); inputRef.current?.focus(); }}
                        style={{ textAlign: 'left', padding: '10px 12px', border: 'none', background: 'transparent', borderRadius: '10px', fontSize: '13.5px', color: '#0F172A', cursor: 'pointer', lineHeight: 1.35 }}
                        onMouseEnter={(e) => { e.currentTarget.style.background = '#F0FDF4'; }}
                        onMouseLeave={(e) => { e.currentTarget.style.background = 'transparent'; }}
                      >
                        {chip}
                      </button>
                    ))}
                  </div>
                )}

                <button
                  type="button"
                  onClick={() => fileInputRef.current?.click()}
                  disabled={isUploading}
                  className="msg-attach-btn"
                  aria-label="Send a photo"
                  title="Send a photo"
                  style={{ width: '40px', height: '40px', borderRadius: '50%', border: '1px solid #CBD5E1', background: '#F8FAFC', color: '#475569', fontSize: '18px', cursor: isUploading ? 'not-allowed' : 'pointer', display: 'flex', alignItems: 'center', justifyContent: 'center', flexShrink: 0 }}
                >
                  {isUploading ? <Icon name="pending" /> : <Icon name="camera" />}
                </button>
                <button
                  type="button"
                  onClick={() => setShowQuick((v) => !v)}
                  aria-haspopup="menu"
                  aria-expanded={showQuick}
                  aria-label="Quick replies"
                  title="Quick replies"
                  className="msg-attach-btn"
                  style={{ width: '40px', height: '40px', borderRadius: '50%', border: '1px solid #CBD5E1', background: showQuick ? '#EFFDF5' : '#F8FAFC', color: showQuick ? '#0E4A27' : '#475569', fontSize: '18px', cursor: 'pointer', display: 'flex', alignItems: 'center', justifyContent: 'center', flexShrink: 0 }}
                >
                  <Icon name="bolt" />
                </button>

                <textarea
                  ref={inputRef}
                  rows={1}
                  placeholder="Message"
                  value={inputText}
                  maxLength={2000}
                  aria-label="Message"
                  onChange={(e) => {
                    setInputText(e.target.value);
                    e.currentTarget.style.height = 'auto';
                    e.currentTarget.style.height = `${Math.min(e.currentTarget.scrollHeight, 120)}px`;
                  }}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.shiftKey) {
                      e.preventDefault();
                      handleSendMessage();
                    }
                    if (e.key === 'Escape') setShowQuick(false);
                  }}
                  disabled={isSending}
                  className="msg-input-field"
                  style={{
                    flex: 1,
                    minWidth: 0, // without it the box keeps its default width and pushes the Send button out of the panel
                    resize: 'none',
                    height: '40px',
                    maxHeight: '120px',
                    padding: '9px 16px',
                    lineHeight: 1.4,
                    borderRadius: '20px',
                    border: '1.5px solid #CBD5E1',
                    fontSize: '14px',
                    fontFamily: 'inherit',
                    outline: 'none',
                    background: '#F8FAFC',
                    color: '#0F172A',
                  }}
                  onFocus={(e) => { e.currentTarget.style.borderColor = '#16A34A'; e.currentTarget.style.background = '#FFFFFF'; }}
                  onBlur={(e) => { e.currentTarget.style.borderColor = '#CBD5E1'; e.currentTarget.style.background = '#F8FAFC'; }}
                />

                <button
                  type="button"
                  onClick={() => handleSendMessage()}
                  disabled={!inputText.trim() || isSending}
                  className="msg-send-btn"
                  aria-label="Send"
                  title="Send"
                  style={{
                    width: '40px',
                    height: '40px',
                    padding: 0,
                    borderRadius: '50%',
                    border: 'none',
                    background: inputText.trim() && !isSending ? '#0E4A27' : '#CBD5E1',
                    color: '#FFFFFF',
                    fontSize: '16px',
                    cursor: inputText.trim() && !isSending ? 'pointer' : 'default',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    boxShadow: inputText.trim() ? '0 3px 8px rgba(14, 74, 39, 0.3)' : 'none',
                    flexShrink: 0,
                  }}
                >
                  <Icon name="send" />
                </button>
              </div>
            </>
          ) : (
            /* Empty State when no conversation is selected */
            <div
              style={{
                flex: 1,
                display: 'flex',
                flexDirection: 'column',
                alignItems: 'center',
                justifyContent: 'center',
                color: '#64748B',
                padding: '40px',
                textAlign: 'center',
                background: '#FAFAFA',
              }}
            >
              <div
                style={{
                  width: '90px',
                  height: '90px',
                  borderRadius: '50%',
                  background: '#F0FDF4',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  fontSize: '44px',
                  marginBottom: '18px',
                  border: '2px dashed #86EFAC',
                }}
              >
                <Icon name="message" />
              </div>
              <h2 style={{ fontSize: '22px', fontWeight: 900, color: '#0E4A27', margin: '0 0 8px 0' }}>
                Your Direct Trade Discussions
              </h2>
              <p style={{ fontSize: '14px', maxWidth: '440px', lineHeight: 1.5, margin: '0 0 24px 0' }}>
                Select a conversation from the left sidebar, or initiate inquiries with farmers and suppliers directly
                from crop cards and supply products.
              </p>
              <div style={{ display: 'flex', gap: '12px' }}>
                <button
                  onClick={() => navigate('/produce')}
                  className="btn btn-primary"
                  style={{ padding: '10px 20px', fontWeight: 800, fontSize: '14px' }}
                >
                  <Icon name="crop" /> Explore Fresh Crops
                </button>
                <button
                  onClick={() => navigate('/supply')}
                  className="btn btn-secondary"
                  style={{ padding: '10px 20px', fontWeight: 800, fontSize: '14px' }}
                >
                  <Icon name="store" /> Agri-Supply Store
                </button>
              </div>
            </div>
          )}
        </div>

        {/* ─── COLUMN 3: Context & Participant Inspector ─── */}
        {showInspector && activeConversation && (
          <div
            className="msg-col-inspector"
            role="dialog"
            aria-label="Chat details"
            style={{
              borderLeft: '1px solid #E2E8F0',
              background: '#F8FAFC',
              display: 'flex',
              flexDirection: 'column',
              overflowY: 'auto',
              padding: '16px',
            }}
          >
            {/* Header */}
            <div
              style={{
                display: 'flex',
                justifyContent: 'space-between',
                alignItems: 'center',
                marginBottom: '14px',
                paddingBottom: '10px',
                borderBottom: '1px solid #E2E8F0',
              }}
            >
              <h4 style={{ margin: 0, fontSize: '13px', fontWeight: 800, color: '#0F172A', textTransform: 'uppercase' }}>
                Participant & Deal Info
              </h4>
              <CloseButton onClick={() => setShowInspector(false)} label="Close inspector" size="sm" variant="plain" />
            </div>

            {/* Profile Card */}
            <div
              style={{
                background: '#FFFFFF',
                borderRadius: '14px',
                padding: '16px',
                border: '1px solid #E2E8F0',
                textAlign: 'center',
                marginBottom: '14px',
                boxShadow: '0 1px 3px rgba(0,0,0,0.04)',
              }}
            >
              <div style={{ position: 'relative', width: '64px', margin: '0 auto 10px auto' }}>
              <div
                style={{
                  width: '64px',
                  height: '64px',
                  borderRadius: '50%',
                  background: 'linear-gradient(135deg, #0E4A27 0%, #166534 100%)',
                  color: '#FFFFFF',
                  margin: 0,
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  fontSize: '24px',
                  fontWeight: 900,
                  overflow: 'hidden',
                  border: '2px solid #BBF7D0',
                }}
              >
                {otherParticipant?.photoUrl ? (
                  <img
                    src={getImageUrl(otherParticipant.photoUrl)}
                    alt={otherParticipant.name}
                    style={{ width: '100%', height: '100%', objectFit: 'cover' }}
                  />
                ) : (
                  (otherParticipant?.name?.[0] || 'U').toUpperCase()
                )}
              </div>
              <PresenceDot userId={otherParticipant?.userId} size={12} />
              </div>
              <h3 style={{ margin: '0 0 4px 0', fontSize: '16px', fontWeight: 800, color: '#0F172A' }}>
                {getParticipantDisplayName(otherParticipant)}
              </h3>
              <div
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: '4px',
                  padding: '3px 10px',
                  borderRadius: '12px',
                  background: '#EFFDF5',
                  color: '#15803D',
                  fontSize: '12px',
                  fontWeight: 800,
                  textTransform: 'capitalize',
                  marginBottom: '10px',
                }}
              >
                <span>✓</span>
                <span>Verified {otherParticipant?.role || 'User'}</span>
              </div>
              <div style={{ fontSize: '12px', color: '#64748B', display: 'flex', flexDirection: 'column', gap: '4px' }}>
                <span><Icon name="location" /> Northern Mindanao, Philippines</span>
                <span><Icon name="shield" /> AgriConnect Trust Verified</span>
              </div>
            </div>

            {/* Context Item Specs Card vs Support Channel Overview */}
            {activeConversation.context && activeConversation.context.title && (
              isSupportChat ? (
                /* Support Channel Info Overview */
                <div
                  style={{
                    background: '#FFFFFF',
                    borderRadius: '14px',
                    padding: '16px',
                    border: '1px solid #E2E8F0',
                    marginBottom: '14px',
                    boxShadow: '0 1px 3px rgba(0,0,0,0.04)',
                  }}
                >
                  <div style={{ fontSize: '11px', fontWeight: 800, color: '#64748B', textTransform: 'uppercase', marginBottom: '8px' }}>
                    Support Channel Info
                  </div>
                  <div style={{ fontSize: '15px', fontWeight: 900, color: '#0F172A', marginBottom: '4px' }}>
                    {activeConversation.context.title}
                  </div>
                  <div style={{ fontSize: '12px', color: '#475569', lineHeight: 1.5, marginBottom: '12px' }}>
                    {otherParticipant?.role === 'super_admin'
                      ? 'Direct technical assistance channel for platform issues, account verification, and system inquiries.'
                      : `Official agricultural helpdesk channel for ${user?.municipality || 'municipal'} farmers, subsidies, and RSBSA assistance.`}
                  </div>

                  <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
                    {isLguRole(otherParticipant?.role) && (
                      <button
                        onClick={() => navigate('/programs')}
                        className="btn btn-primary"
                        style={{ width: '100%', padding: '9px 0', fontSize: '13px', fontWeight: 800 }}
                      >
                        <Icon name="list" /> Municipal Agri Programs
                      </button>
                    )}
                  </div>
                </div>
              ) : (
                /* Commercial E-Commerce Product Spec Card */
                <div
                  style={{
                    background: '#FFFFFF',
                    borderRadius: '14px',
                    padding: '16px',
                    border: '1px solid #E2E8F0',
                    marginBottom: '14px',
                    boxShadow: '0 1px 3px rgba(0,0,0,0.04)',
                  }}
                >
                  <div style={{ fontSize: '11px', fontWeight: 800, color: '#64748B', textTransform: 'uppercase', marginBottom: '8px' }}>
                    Referenced Item
                  </div>
                  {activeConversation.context.image && (
                    <img
                      src={getImageUrl(activeConversation.context.image)}
                      alt={activeConversation.context.title}
                      style={{
                        width: '100%',
                        height: '140px',
                        borderRadius: '10px',
                        objectFit: 'cover',
                        marginBottom: '10px',
                        border: '1px solid #E2E8F0',
                      }}
                    />
                  )}
                  <div style={{ fontSize: '15px', fontWeight: 900, color: '#0F172A', marginBottom: '4px' }}>
                    {activeConversation.context.title}
                  </div>
                  <div style={{ fontSize: '16px', fontWeight: 900, color: '#0E4A27', marginBottom: '12px' }}>
                    ₱{activeConversation.context.price?.toLocaleString()}
                    {activeConversation.context.unit ? ` / ${activeConversation.context.unit}` : ''}
                  </div>

                  <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
                    {activeConversation.context.type === 'produce' && (
                      <button
                        onClick={() => navigate('/produce')}
                        className="btn btn-primary"
                        style={{ width: '100%', padding: '9px 0', fontSize: '13px', fontWeight: 800 }}
                      >
                        <Icon name="bag" /> Buy This Crop
                      </button>
                    )}
                    {activeConversation.context.type === 'supply' && (
                      <button
                        onClick={() => navigate('/supply')}
                        className="btn btn-primary"
                        style={{ width: '100%', padding: '9px 0', fontSize: '13px', fontWeight: 800 }}
                      >
                        <Icon name="bag" /> Order Supply Input
                      </button>
                    )}
                    {activeConversation.context.type === 'produce_order' && (
                      <button
                        onClick={() => navigate('/produce/orders')}
                        className="btn btn-secondary"
                        style={{ width: '100%', padding: '9px 0', fontSize: '13px', fontWeight: 800 }}
                      >
                        <Icon name="receipt" /> View Order History
                      </button>
                    )}
                    {activeConversation.context.type === 'supply_order' && (
                      <button
                        onClick={() => navigate('/supply/orders')}
                        className="btn btn-secondary"
                        style={{ width: '100%', padding: '9px 0', fontSize: '13px', fontWeight: 800 }}
                      >
                        <Icon name="receipt" /> View Supply Order
                      </button>
                    )}
                  </div>
                </div>
              )
            )}

            {/* Trading Guidelines / Safety Tips vs Official Governance Notice */}
            {isSupportChat ? (
              <div
                style={{
                  background: '#EFFDF5',
                  border: '1px solid #BBF7D0',
                  borderRadius: '12px',
                  padding: '12px 14px',
                  fontSize: '12px',
                  color: '#14532D',
                  lineHeight: 1.45,
                }}
              >
                <div style={{ fontWeight: 800, display: 'flex', alignItems: 'center', gap: '6px', marginBottom: '4px' }}>
                  <span><Icon name="shield" /></span>
                  <span>Official Security Notice</span>
                </div>
                This is an official AgriConnect support channel. Government staff and system admins will <strong>NEVER</strong> ask for your password or payment PIN.
              </div>
            ) : (
              <div
                style={{
                  background: '#FEF3C7',
                  border: '1px solid #FDE68A',
                  borderRadius: '12px',
                  padding: '12px 14px',
                  fontSize: '12px',
                  color: '#92400E',
                  lineHeight: 1.45,
                }}
              >
                <div style={{ fontWeight: 800, display: 'flex', alignItems: 'center', gap: '6px', marginBottom: '4px' }}>
                  <span><Icon name="tip" /></span>
                  <span>Safe Trading Tip</span>
                </div>
                For produce batches, verify unit quantities (kg/sacks) and agree on COD or pickup terms prior to
                fulfillment.
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
};
