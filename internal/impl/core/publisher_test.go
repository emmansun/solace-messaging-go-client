// solace-messaging-go-client
//
// Copyright 2021-2026 Solace Corporation. All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package core

import (
	"sync"
	"testing"
	"time"
	"unsafe"
)

func TestSolClientPublisherAwaitWritable(t *testing.T) {
	publisher := newCcsmpPublisher(nil, nil, nil)
	c := make(chan error)
	go func() {
		c <- publisher.AwaitWritable(nil)
	}()
	select {
	case <-c:
		t.Error("did not expect to receive anything from the channel until a writable event was emitted")
	case <-time.After(100 * time.Millisecond):
		// success
	}
	publisher.onCanSend()
	select {
	case err := <-c:
		if err != nil {
			t.Errorf("did not expect error from AwaitWritable, got %s", err)
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("expected to receive result from AwaitWritable, timed out after 100ms")
	}
}

func TestSolClientPublisherAwaitWritableWithChannelInterrupt(t *testing.T) {
	interrupt := make(chan struct{})
	publisher := newCcsmpPublisher(nil, nil, nil)
	c := make(chan error)
	go func() {
		c <- publisher.AwaitWritable(interrupt)
	}()
	select {
	case <-c:
		t.Error("did not expect to receive anything from the channel until a writable event was emitted")
	case <-time.After(100 * time.Millisecond):
		// success
	}
	close(interrupt)
	select {
	case err := <-c:
		if err == nil {
			t.Errorf("expected error from AwaitWritable, got nil")
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("expected to receive result from AwaitWritable, timed out after 100ms")
	}
}

func TestSolClientPublisherOnReplyMessageMissingEntryReleasesReadLock(t *testing.T) {
	publisher := newCcsmpPublisher(nil, nil, nil)
	// Use the address of a live heap object as the dispatch key so unsafe pointer
	// conversions remain valid under go vet and the race detector's checkptr.
	dispatchPtr := uintptr(unsafe.Pointer(publisher))
	publisher.rxLock.Lock()
	publisher.publisherRxReplyMap[dispatchPtr] = &ccsmpReplyCorrelation{
		handler: func(message Repliable, correlationId string) bool {
			return true
		},
	}
	publisher.rxLock.Unlock()

	// Remove the entry to simulate a reply callback arriving after the handler was removed.
	publisher.rxLock.Lock()
	delete(publisher.publisherRxReplyMap, dispatchPtr)
	publisher.rxLock.Unlock()

	var reply Repliable
	if publisher.onReplyMessage(reply, unsafe.Pointer(publisher), "corr") {
		t.Error("expected late reply callback for a removed entry to return false")
	}

	// A leaked read lock would block a subsequent write lock.
	acquired := make(chan struct{})
	go func() {
		publisher.rxLock.Lock()
		delete(publisher.publisherRxReplyMap, dispatchPtr)
		publisher.rxLock.Unlock()
		close(acquired)
	}()
	select {
	case <-acquired:
	case <-time.After(time.Second):
		t.Fatal("read lock was leaked by onReplyMessage when the entry was missing")
	}
}

func TestSolClientPublisherOnReplyMessageReleasesReadLockBeforeHandler(t *testing.T) {
	publisher := newCcsmpPublisher(nil, nil, nil)
	dispatchPtr := uintptr(unsafe.Pointer(publisher))
	handlerRan := make(chan struct{})
	publisher.rxLock.Lock()
	publisher.publisherRxReplyMap[dispatchPtr] = &ccsmpReplyCorrelation{
		handler: func(message Repliable, correlationId string) bool {
			// The handler must run without the read lock held, otherwise taking the
			// write lock here would deadlock and block handler removal/termination.
			publisher.rxLock.Lock()
			delete(publisher.publisherRxReplyMap, dispatchPtr)
			publisher.rxLock.Unlock()
			close(handlerRan)
			return true
		},
	}
	publisher.rxLock.Unlock()

	var reply Repliable
	result := make(chan bool, 1)
	go func() {
		result <- publisher.onReplyMessage(reply, unsafe.Pointer(publisher), "corr")
	}()
	select {
	case ok := <-result:
		if !ok {
			t.Error("expected reply handler to return true")
		}
	case <-time.After(time.Second):
		t.Fatal("onReplyMessage held the read lock while invoking the handler")
	}
	select {
	case <-handlerRan:
	case <-time.After(time.Second):
		t.Fatal("expected reply handler to run")
	}
}

func TestSolClientPublisherOnReplyMessageConcurrentRemoval(t *testing.T) {
	publisher := newCcsmpPublisher(nil, nil, nil)
	dispatchPtr := uintptr(unsafe.Pointer(publisher))
	const goroutines = 8
	const iterations = 1000
	var reply Repliable
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				if publisher.onReplyMessage(reply, unsafe.Pointer(publisher), "late") {
					t.Error("expected late reply callback for a removed entry to return false")
					return
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < iterations; j++ {
			publisher.rxLock.Lock()
			delete(publisher.publisherRxReplyMap, dispatchPtr)
			publisher.rxLock.Unlock()
		}
	}()

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for concurrent onReplyMessage calls; possible read lock leak")
	}
}

func TestCorrelationTagEncoding(t *testing.T) {
	inputPubID := uint64(9728076316212472000)
	expectedOutputPubID := []byte{0xC0, 0x28, 0xBC, 0x37, 0xDE, 0x11, 0x01, 0x87}
	inputMsgID := uint64(13408755611955770000)
	expectedOutputMsgID := []byte{0x90, 0x32, 0xA6, 0xBA, 0x2F, 0x78, 0x15, 0xBA}
	output := toCorrelationTag(inputPubID, inputMsgID)
	for i, b := range append(expectedOutputPubID, expectedOutputMsgID...) {
		if output[i] != b {
			t.Errorf("Expected byte at index %d to equal %d, was %d", i, b, output[i])
		}
	}
}

func TestCorrelationTagDecoding(t *testing.T) {
	expectedOutputPubID := uint64(9728076316212472000)
	inputPubID := []byte{0xC0, 0x28, 0xBC, 0x37, 0xDE, 0x11, 0x01, 0x87}
	expectedOutputMsgID := uint64(13408755611955770000)
	inputMsgID := []byte{0x90, 0x32, 0xA6, 0xBA, 0x2F, 0x78, 0x15, 0xBA}
	outputPubID, outputMsgID, ok := fromCorrelationTag(append(inputPubID, inputMsgID...))
	if !ok {
		t.Error("expected ok to be true")
	}
	if outputPubID != expectedOutputPubID {
		t.Errorf("expected output publisher id %d to equal %d", outputPubID, expectedOutputPubID)
	}
	if outputMsgID != expectedOutputMsgID {
		t.Errorf("expected output msg id %d to equal %d", outputMsgID, expectedOutputMsgID)
	}
}

func TestCorrelationTagEncodeDecode(t *testing.T) {
	inputPubID := uint64(9728076316212472000)
	inputMsgID := uint64(13408755611955770000)
	correlationTag := toCorrelationTag(inputPubID, inputMsgID)
	outputPubID, outputMsgID, ok := fromCorrelationTag(correlationTag)
	if !ok {
		t.Error("expected ok to be true")
	}
	if outputPubID != inputPubID {
		t.Errorf("expected output publisher id %d to equal %d", outputPubID, inputPubID)
	}
	if outputMsgID != inputMsgID {
		t.Errorf("expected output msg id %d to equal %d", outputMsgID, inputMsgID)
	}
}
